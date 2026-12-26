package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// Times are Unix seconds. done_at is 0 while the item is open.
const checklistSchema = `
CREATE TABLE IF NOT EXISTS azumi_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    done_by TEXT NOT NULL DEFAULT '',
    done_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS azumi_items_chat ON azumi_items (chat, done_at);
`

// checklistStore is the only one that reads and writes the items of the checklists.
type checklistStore struct{ database *sql.DB }

type item struct {
	id     int64
	text   string
	doneBy string
}

// all lists the open items first.
func (s checklistStore) all(ctx context.Context, chat messaging.Address) ([]item, error) {
	return s.query(ctx, `WHERE chat = ? ORDER BY done_at > 0, id`, chat)
}

func (s checklistStore) open(ctx context.Context, chat messaging.Address) ([]item, error) {
	return s.query(ctx, `WHERE chat = ? AND done_at = 0 ORDER BY id`, chat)
}

// done lists up to most items, the last one done first.
func (s checklistStore) done(ctx context.Context, chat messaging.Address, most int) ([]item, error) {
	return s.query(ctx, `WHERE chat = ? AND done_at > 0 ORDER BY done_at DESC, id DESC LIMIT ?`, chat, most)
}

func (s checklistStore) countOpen(ctx context.Context) (int, error) {
	return countRows(ctx, s.database, `SELECT count(*) FROM azumi_items WHERE done_at = 0`)
}

// The four below return the items that they changed.

func (s checklistStore) add(ctx context.Context, chat messaging.Address, texts []string) ([]item, error) {
	return s.change(ctx, `INSERT INTO azumi_items (chat, text) SELECT ?, value FROM json_each(?) ORDER BY key`,
		chat, list(texts))
}

func (s checklistStore) complete(
	ctx context.Context, chat messaging.Address, numbers []int64, by string, at time.Time,
) ([]item, error) {
	return s.change(ctx, `
UPDATE azumi_items SET done_by = ?, done_at = ?
WHERE chat = ? AND done_at = 0 AND id IN (SELECT value FROM json_each(?))`, by, at.Unix(), chat, list(numbers))
}

func (s checklistStore) reopen(ctx context.Context, chat messaging.Address, numbers []int64) ([]item, error) {
	return s.change(ctx, `
UPDATE azumi_items SET done_by = '', done_at = 0
WHERE chat = ? AND done_at > 0 AND id IN (SELECT value FROM json_each(?))`, chat, list(numbers))
}

// remove drops the items with the numbers, and with isDone also all that are done.
func (s checklistStore) remove(ctx context.Context, chat messaging.Address, numbers []int64, isDone bool) ([]item, error) {
	return s.change(ctx, `
DELETE FROM azumi_items
WHERE chat = ? AND (id IN (SELECT value FROM json_each(?)) OR (? AND done_at > 0))`, chat, list(numbers), isDone)
}

func (s checklistStore) change(ctx context.Context, statement string, args ...any) ([]item, error) {
	return module.Read(ctx, s.database, scanItem, statement+` RETURNING id, text, done_by`, args...)
}

func (s checklistStore) query(ctx context.Context, which string, args ...any) ([]item, error) {
	return module.Read(ctx, s.database, scanItem, `SELECT id, text, done_by FROM azumi_items `+which, args...)
}

func scanItem(rows *sql.Rows) (item, error) {
	var one item

	err := rows.Scan(&one.id, &one.text, &one.doneBy)

	return one, err
}

func carryItem(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	query := `UPDATE azumi_items SET chat = ? WHERE chat = ? AND id = ?`
	if trip.IsCopy {
		query = `INSERT INTO azumi_items (chat, text, done_by, done_at)
SELECT ?, text, done_by, done_at FROM azumi_items WHERE chat = ? AND id = ?`
	}

	return module.CarryRow(ctx, change, query, trip.To, trip.From, trip.Load)
}

func deleteItems(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_items WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the checklist of a chat: %w", err)
	}

	return nil
}
