package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// An exchange is a question and its answer, and its parent is the one before it
// in the thread. A long answer takes several messages, and a user may reply to
// any of them. Times are Unix seconds.
const threadsSchema = `
CREATE TABLE IF NOT EXISTS assistant_exchanges (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    parent INTEGER NOT NULL,
    asker TEXT NOT NULL DEFAULT '',
    question TEXT NOT NULL,
    mime TEXT NOT NULL,
    picture BLOB,
    used TEXT NOT NULL DEFAULT '[]',
    answer TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_exchanges_at ON assistant_exchanges (at);
CREATE TABLE IF NOT EXISTS assistant_messages (
    chat TEXT NOT NULL,
    message TEXT NOT NULL,
    exchange INTEGER NOT NULL REFERENCES assistant_exchanges (id) ON DELETE CASCADE,
    PRIMARY KEY (chat, message)
);
CREATE INDEX IF NOT EXISTS assistant_messages_exchange ON assistant_messages (exchange);
`

const (
	// maxExchanges bounds what a long thread costs.
	maxExchanges = 20
	// pause ends a conversation in which nobody replies to a message. The API
	// caches a thread for as long, so to go on with one costs little.
	pause = 5 * time.Minute
)

// exchange has an empty answer when a tool gave it, such as a sticker.
type exchange struct {
	question question
	used     []toolUse
	answer   string
}

// thread is what was said before a message, oldest first. last is the ID of its
// newest exchange, or 0 without one.
type thread struct {
	exchanges []exchange
	last      int64
}

func (t thread) found() bool { return t.last != 0 }

type threads struct {
	database *sql.DB
}

// behind is the thread that msg continues. A reply continues the one of its
// answer. Any other message continues the last one of the chat, whoever asked,
// because people answer a question of the bot without replying to it.
func (t threads) behind(ctx context.Context, msg messaging.Message) (thread, error) {
	query, args := `SELECT id FROM assistant_exchanges WHERE chat = ? AND at > ? ORDER BY id DESC LIMIT 1`,
		[]any{msg.Chat, msg.Time.Add(-pause).Unix()}
	if msg.Quoted != nil {
		query, args = `SELECT exchange FROM assistant_messages WHERE chat = ? AND message = ?`, []any{msg.Chat, msg.Quoted.ID}
	}

	var past thread

	err := t.database.QueryRowContext(ctx, query, args...).Scan(&past.last)
	if errors.Is(err, sql.ErrNoRows) {
		return thread{}, nil
	}

	if err != nil {
		return thread{}, fmt.Errorf("find a thread: %w", err)
	}

	past.exchanges, err = t.upTo(ctx, past.last)

	return past, err
}

func (t threads) upTo(ctx context.Context, last int64) ([]exchange, error) {
	rows, err := t.database.QueryContext(ctx, `
WITH RECURSIVE thread(id, parent, depth) AS (
    SELECT id, parent, 1 FROM assistant_exchanges WHERE id = ?1
    UNION ALL
    SELECT e.id, e.parent, depth + 1
    FROM assistant_exchanges e JOIN thread ON e.id = thread.parent
    WHERE depth < ?2
)
SELECT asker, question, mime, picture, used, answer, at FROM thread JOIN assistant_exchanges USING (id) ORDER BY depth DESC`,
		last, maxExchanges)
	if err != nil {
		return nil, fmt.Errorf("read a thread: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var past []exchange

	for rows.Next() {
		var (
			made  exchange
			used  string
			asked int64
		)

		err := rows.Scan(&made.question.from, &made.question.text, &made.question.picture.mime, &made.question.picture.data, &used, &made.answer, &asked)
		if err != nil {
			return nil, fmt.Errorf("read an exchange: %w", err)
		}

		made.used, err = decodeUses(used)
		if err != nil {
			return nil, err
		}

		made.question.at = time.Unix(asked, 0)
		past = append(past, made)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read a thread: %w", err)
	}

	return past, nil
}

// save keeps the exchange that msg started and sent answered, after parent.
func (t threads) save(
	ctx context.Context, msg messaging.Message, sent messaging.Sent, parent int64, made exchange,
) error {
	used, err := encodeUses(made.used)
	if err != nil {
		return err
	}

	change, err := t.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save an exchange: %w", err)
	}
	defer change.Rollback() //nolint:errcheck // It does nothing after Commit.

	var saved int64

	err = change.QueryRowContext(ctx, `
INSERT INTO assistant_exchanges (chat, parent, asker, question, mime, picture, used, answer, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		msg.Chat, parent, made.question.from, made.question.text, made.question.picture.mime, made.question.picture.data, used, made.answer,
		made.question.at.Unix()).Scan(&saved)
	if err != nil {
		return fmt.Errorf("save an exchange: %w", err)
	}

	// Telegram counts messages from the start again in a group that it upgrades.
	for _, message := range sent.IDs {
		_, err = change.ExecContext(ctx,
			`INSERT OR REPLACE INTO assistant_messages (chat, message, exchange) VALUES (?, ?, ?)`, msg.Chat, message, saved)
		if err != nil {
			return fmt.Errorf("save a message of an answer: %w", err)
		}
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("save an exchange: %w", err)
	}

	return nil
}

func (t threads) reset(ctx context.Context, chat messaging.Address) error {
	_, err := module.Change(ctx, t.database, `DELETE FROM assistant_exchanges WHERE chat = ?`, chat)

	return err
}

func (t threads) forget(ctx context.Context, before time.Time) error {
	_, err := module.Change(ctx, t.database, `DELETE FROM assistant_exchanges WHERE at < ?`, before.Unix())

	return err
}
