package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// A row sends what was written in source to target. upto is the number of the last
// message in the journal that a summary covered, and since is when that summary was
// made. looked is until when the pattern was compared with the clock. Times are Unix
// seconds, and 0 is never.
const summariesSchema = `
CREATE TABLE IF NOT EXISTS azumi_summaries (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    source TEXT NOT NULL,
    target TEXT NOT NULL,
    pattern TEXT NOT NULL,
    is_on INTEGER NOT NULL,
    upto INTEGER NOT NULL,
    since INTEGER NOT NULL,
    looked INTEGER NOT NULL,
    sent INTEGER NOT NULL DEFAULT 0,
    problem TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS azumi_summaries_source ON azumi_summaries (source);
`

// summariesStore is the only one that reads and writes the planned summaries.
type summariesStore struct{ database *sql.DB }

type summary struct {
	id                  int64
	source, target      messaging.Address
	pattern             string
	isOn                bool
	upto                int64
	since, looked, sent time.Time
	problem             string
}

// covers reports whether a summary of chat is on.
func (s summariesStore) covers(ctx context.Context, chat messaging.Address) (bool, error) {
	var isSource bool

	err := s.database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM azumi_summaries WHERE source = ? AND is_on)`,
		chat).Scan(&isSource)
	if err != nil {
		return false, fmt.Errorf("look for summaries of a chat: %w", err)
	}

	return isSource, nil
}

func (s summariesStore) all(ctx context.Context) ([]summary, error) {
	return s.query(ctx, `ORDER BY source, id`)
}

func (s summariesStore) on(ctx context.Context) ([]summary, error) {
	return s.query(ctx, `WHERE is_on ORDER BY id`)
}

// find refuses for a summary that is gone.
func (s summariesStore) find(ctx context.Context, id string) (*summary, error) {
	found, err := s.query(ctx, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}

	if len(found) == 0 {
		return nil, messaging.Refuse("That summary is gone.")
	}

	return &found[0], nil
}

func (s summariesStore) query(ctx context.Context, which string, args ...any) ([]summary, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (summary, error) {
		var (
			one                 summary
			since, looked, sent int64
		)

		err := rows.Scan(&one.id, &one.source, &one.target, &one.pattern, &one.isOn, &one.upto,
			&since, &looked, &sent, &one.problem)
		one.since, one.looked, one.sent = time.Unix(since, 0), time.Unix(looked, 0), time.Unix(sent, 0)

		return one, err
	}, `
SELECT id, source, target, pattern, is_on, upto, since, looked, sent, problem FROM azumi_summaries `+which, args...)
}

// save adds a summary without an id, and writes over the one that has it.
func (s summariesStore) save(ctx context.Context, one *summary) error {
	values := []any{
		one.source, one.target, one.pattern, one.isOn, one.upto, one.since.Unix(), one.looked.Unix(),
	}
	statement := `
INSERT INTO azumi_summaries (source, target, pattern, is_on, upto, since, looked) VALUES (?, ?, ?, ?, ?, ?, ?)`

	if one.id != 0 {
		statement = `
UPDATE azumi_summaries SET source = ?, target = ?, pattern = ?, is_on = ?, upto = ?, since = ?, looked = ?
WHERE id = ?`

		values = append(values, one.id)
	}

	_, err := s.database.ExecContext(ctx, statement, values...)
	if err != nil {
		return fmt.Errorf("save a summary: %w", err)
	}

	return nil
}

func (s summariesStore) remove(ctx context.Context, id string) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM azumi_summaries WHERE id = ?`, id)

	return err
}

// claim moves looked to now. It reports false when another run was faster.
func (s summariesStore) claim(ctx context.Context, one *summary, now time.Time) (bool, error) {
	return module.Change(ctx, s.database,
		`UPDATE azumi_summaries SET looked = ? WHERE id = ? AND looked = ? AND is_on`, now.Unix(), one.id, one.looked.Unix())
}

// fail keeps why a summary was not sent, even when the bot is stopping.
func (s summariesStore) fail(ctx context.Context, id int64, problem string) error {
	_, err := s.database.ExecContext(context.WithoutCancel(ctx), `UPDATE azumi_summaries SET problem = ? WHERE id = ?`,
		problem, id)
	if err != nil {
		return fmt.Errorf("keep why a summary failed: %w", err)
	}

	return nil
}

// finish keeps what a summary covered. People have it by now, so a stopping bot
// still writes it down.
func (s summariesStore) finish(ctx context.Context, id, upto int64, now time.Time) error {
	_, err := s.database.ExecContext(context.WithoutCancel(ctx),
		`UPDATE azumi_summaries SET upto = ?, since = ?, sent = ?, problem = '' WHERE id = ?`,
		upto, now.Unix(), now.Unix(), id)
	if err != nil {
		return fmt.Errorf("keep what a summary covered: %w", err)
	}

	return nil
}

func deleteSummaries(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_summaries WHERE source = ?1 OR target = ?1`, chat)
	if err != nil {
		return fmt.Errorf("delete the summaries of a chat: %w", err)
	}

	return nil
}
