package yunta

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
)

// Times are Unix seconds.
const historySchema = `
CREATE TABLE IF NOT EXISTS yunta_exchanges (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    asker TEXT NOT NULL,
    question TEXT NOT NULL,
    used TEXT NOT NULL,
    answer TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS yunta_exchanges_chat ON yunta_exchanges (chat, id);
`

// maxExchanges is how much of its conversation a chat keeps. It has no age,
// because a group goes on where it was after a quiet week.
const maxExchanges = 10

// history is the one conversation that each chat has with the bot, whoever asks.
type history struct {
	database *sql.DB
}

// of is the conversation of chat, oldest first.
func (h history) of(ctx context.Context, chat messaging.Address) ([]ai.Exchange, error) {
	rows, err := h.database.QueryContext(ctx,
		`SELECT asker, question, used, answer, at FROM yunta_exchanges WHERE chat = ? ORDER BY id DESC LIMIT ?`,
		chat, maxExchanges)
	if err != nil {
		return nil, fmt.Errorf("read the conversation: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	past := make([]ai.Exchange, 0, maxExchanges)

	for rows.Next() {
		var (
			made    ai.Exchange
			seconds int64
		)

		err := rows.Scan(&made.Question.From, &made.Question.Text, &made.Used, &made.Answer, &seconds)
		if err != nil {
			return nil, fmt.Errorf("read an exchange: %w", err)
		}

		made.Question.At = time.Unix(seconds, 0)
		past = append(past, made)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the conversation: %w", err)
	}

	slices.Reverse(past)

	return past, nil
}

// save adds made to the conversation, without its picture, and drops what is too
// old for it.
func (h history) save(ctx context.Context, msg messaging.Message, made ai.Exchange) error {
	asked := made.Question.WithoutPicture()

	_, err := h.database.ExecContext(ctx,
		`INSERT INTO yunta_exchanges (chat, asker, question, used, answer, at) VALUES (?, ?, ?, ?, ?, ?)`,
		msg.Chat, asked.From, asked.Text, made.Used, made.Answer, asked.At.Unix())
	if err != nil {
		return fmt.Errorf("save an exchange: %w", err)
	}

	_, err = h.database.ExecContext(ctx, `
DELETE FROM yunta_exchanges WHERE chat = ?1 AND id NOT IN (
    SELECT id FROM yunta_exchanges WHERE chat = ?1 ORDER BY id DESC LIMIT ?2
)`, msg.Chat, maxExchanges)
	if err != nil {
		return fmt.Errorf("drop old exchanges: %w", err)
	}

	return nil
}

func deleteConversation(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM yunta_exchanges WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the conversation of a chat: %w", err)
	}

	return nil
}

func (h history) clear(ctx context.Context, chat messaging.Address) error {
	_, err := h.database.ExecContext(ctx, `DELETE FROM yunta_exchanges WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("clear the conversation: %w", err)
	}

	return nil
}
