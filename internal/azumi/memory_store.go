package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// Times are Unix seconds. The chat is empty for what holds in every chat.
const memorySchema = `
CREATE TABLE IF NOT EXISTS azumi_memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    author TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_memories_chat ON azumi_memories (chat);
`

// everywhere is the chat of a memory that every chat has.
const everywhere messaging.Address = ""

// memoryStore is the only one that reads and writes the memories.
type memoryStore struct{ database *sql.DB }

type memory struct {
	id     int64
	chat   messaging.Address
	text   string
	author string
	at     time.Time
}

// all lists the newest first.
func (s memoryStore) all(ctx context.Context) ([]memory, error) {
	return s.query(ctx, `ORDER BY id DESC`)
}

// of lists what only chat has.
func (s memoryStore) of(ctx context.Context, chat messaging.Address) ([]memory, error) {
	return s.query(ctx, `WHERE chat = ? ORDER BY id`, chat)
}

// seenBy lists what chat has, with what every chat has.
func (s memoryStore) seenBy(ctx context.Context, chat messaging.Address) ([]memory, error) {
	return s.query(ctx, `WHERE chat IN (?, ?) ORDER BY id`, chat, everywhere)
}

func (s memoryStore) query(ctx context.Context, which string, args ...any) ([]memory, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (memory, error) {
		var (
			one     memory
			seconds int64
		)

		err := rows.Scan(&one.id, &one.chat, &one.text, &one.author, &seconds)
		one.at = time.Unix(seconds, 0)

		return one, err
	}, `SELECT id, chat, text, author, at FROM azumi_memories `+which, args...)
}

func (s memoryStore) count(ctx context.Context) (int, error) {
	return countRows(ctx, s.database, `SELECT count(*) FROM azumi_memories`)
}

// add returns the number of the new memory.
func (s memoryStore) add(ctx context.Context, fact *memory) (int64, error) {
	saved, err := s.database.ExecContext(ctx, `INSERT INTO azumi_memories (chat, text, author, at) VALUES (?, ?, ?, ?)`,
		fact.chat, fact.text, fact.author, fact.at.Unix())
	if err != nil {
		return 0, fmt.Errorf("save a memory: %w", err)
	}

	number, err := saved.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("number a memory: %w", err)
	}

	return number, nil
}

// removeSeenBy drops a memory that chat can see, so that nobody deletes what another
// chat keeps. It refuses when there is none.
func (s memoryStore) removeSeenBy(ctx context.Context, chat messaging.Address, number int64) (string, error) {
	dropped, err := module.Read(ctx, s.database, scanText,
		`DELETE FROM azumi_memories WHERE id = ? AND chat IN (?, ?) RETURNING text`, number, chat, everywhere)
	if err != nil {
		return "", err
	}

	if len(dropped) == 0 {
		return "", messaging.Refuse("You remember nothing with the number %d here.", number)
	}

	return dropped[0], nil
}

func (s memoryStore) remove(ctx context.Context, id string) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM azumi_memories WHERE id = ?`, id)

	return err
}

func (s memoryStore) clear(ctx context.Context, chat messaging.Address) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM azumi_memories WHERE chat = ?`, chat)

	return err
}

func (s memoryStore) clearAll(ctx context.Context) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM azumi_memories`)

	return err
}

func carryMemory(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	query := `UPDATE azumi_memories SET chat = ? WHERE chat = ? AND id = ?`
	if trip.IsCopy {
		query = `INSERT INTO azumi_memories (chat, text, author, at)
SELECT ?, text, author, at FROM azumi_memories WHERE chat = ? AND id = ?`
	}

	return module.CarryRow(ctx, change, query, trip.To, trip.From, trip.Load)
}

func deleteMemories(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_memories WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the memories of a chat: %w", err)
	}

	return nil
}
