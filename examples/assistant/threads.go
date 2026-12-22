package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// A row is one message of an answer, since a long answer takes several and a
// user may reply to any of them. The parent is the message that the question
// replied to. Times are Unix seconds.
const schema = `
CREATE TABLE IF NOT EXISTS assistant_answers (
    chat TEXT NOT NULL,
    message TEXT NOT NULL,
    parent TEXT NOT NULL,
    question TEXT NOT NULL,
    answer TEXT NOT NULL,
    at INTEGER NOT NULL,
    PRIMARY KEY (chat, message)
);`

// maxExchanges bounds what a long thread costs.
const maxExchanges = 20

type exchange struct {
	question string
	answer   string
}

type threads struct {
	database *sql.DB
}

func (t threads) prepare(ctx context.Context) error {
	_, err := t.database.ExecContext(ctx, schema)
	if err != nil {
		return fmt.Errorf("create the table of answers: %w", err)
	}

	return nil
}

// upTo is the thread that ends in the answer message, oldest first. It is empty
// for a message that is no answer.
func (t threads) upTo(ctx context.Context, chat messaging.Address, message string) ([]exchange, error) {
	rows, err := t.database.QueryContext(ctx, `
WITH RECURSIVE thread(parent, question, answer, depth) AS (
    SELECT parent, question, answer, 1 FROM assistant_answers WHERE chat = ?1 AND message = ?2
    UNION ALL
    SELECT a.parent, a.question, a.answer, depth + 1
    FROM assistant_answers a JOIN thread ON a.message = thread.parent
    WHERE a.chat = ?1 AND depth < ?3
)
SELECT question, answer FROM thread ORDER BY depth DESC`, chat, message, maxExchanges)
	if err != nil {
		return nil, fmt.Errorf("read a thread: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var thread []exchange

	for rows.Next() {
		var past exchange

		err := rows.Scan(&past.question, &past.answer)
		if err != nil {
			return nil, fmt.Errorf("read an answer: %w", err)
		}

		thread = append(thread, past)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read a thread: %w", err)
	}

	return thread, nil
}

// save keeps the exchange that msg started and sent answered.
func (t threads) save(ctx context.Context, sent messaging.Sent, msg messaging.Message, made exchange) error {
	parent := ""
	if msg.Quoted != nil {
		parent = msg.Quoted.ID
	}

	// Telegram counts messages from the start again in a group that it upgrades.
	for _, id := range sent.IDs {
		_, err := module.Change(ctx, t.database, `
INSERT OR REPLACE INTO assistant_answers (chat, message, parent, question, answer, at) VALUES (?, ?, ?, ?, ?, ?)`,
			msg.Chat, id, parent, made.question, made.answer, msg.Time.Unix())
		if err != nil {
			return err
		}
	}

	return nil
}

func (t threads) forget(ctx context.Context, before time.Time) error {
	_, err := module.Change(ctx, t.database, `DELETE FROM assistant_answers WHERE at < ?`, before.Unix())

	return err
}
