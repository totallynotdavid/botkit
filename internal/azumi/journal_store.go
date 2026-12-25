package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// A row is a message that someone wrote in a chat that the bot reads along in. kind
// is empty for a text. for_bot is set on what people asked the bot and on what it said,
// which is no talk among people. note says what is in the picture, once the model
// looked at it. at is Unix seconds.
const journalSchema = `
CREATE TABLE IF NOT EXISTS azumi_journal (
    number INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    community TEXT NOT NULL,
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    for_bot INTEGER NOT NULL,
    kind TEXT NOT NULL,
    text TEXT NOT NULL,
    picture BLOB,
    note TEXT NOT NULL DEFAULT '',
    looks INTEGER NOT NULL DEFAULT 0,
    at INTEGER NOT NULL,
    UNIQUE (chat, id)
);
CREATE INDEX IF NOT EXISTS azumi_journal_chat ON azumi_journal (chat, number);
CREATE INDEX IF NOT EXISTS azumi_journal_at ON azumi_journal (at);
`

// journalStore is the only one that reads and writes the messages of the journal.
type journalStore struct{ database *sql.DB }

// jotted is a message to keep.
type jotted struct {
	chat, community      messaging.Address
	id, name, kind, text string
	isForBot             bool
	picture              []byte
	at                   time.Time
}

// add leaves a message that is there already as it is.
func (s journalStore) add(ctx context.Context, one *jotted) error {
	_, err := s.database.ExecContext(ctx, `
INSERT OR IGNORE INTO azumi_journal (chat, community, id, name, for_bot, kind, text, picture, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		one.chat, one.community, one.id, one.name, one.isForBot, one.kind, one.text, one.picture, one.at.Unix())
	if err != nil {
		return fmt.Errorf("keep a message: %w", err)
	}

	return nil
}

// photo is a picture that nobody described yet.
type photo struct {
	number, looks int64
	text          string
	data          []byte
}

// unseen lists the oldest photos of all chats.
func (s journalStore) unseen(ctx context.Context, most int) ([]photo, error) {
	return s.photos(ctx, `ORDER BY number LIMIT ?`, most)
}

// unseenAfter lists the last photos of chat since the message with the number.
func (s journalStore) unseenAfter(ctx context.Context, chat messaging.Address, number int64, most int) ([]photo, error) {
	return s.photos(ctx, `AND chat = ? AND number > ? ORDER BY number DESC LIMIT ?`, chat, number, most)
}

// photos lists those that the end of a query picks.
func (s journalStore) photos(ctx context.Context, which string, args ...any) ([]photo, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (photo, error) {
		var one photo

		err := rows.Scan(&one.number, &one.looks, &one.text, &one.data)

		return one, err
	}, `
SELECT number, looks, text, picture FROM azumi_journal
WHERE picture IS NOT NULL AND note = '' AND looks < ? `+which, append([]any{maxLooks}, args...)...)
}

// claim counts a look at a photo. It reports false when another look was faster.
func (s journalStore) claim(ctx context.Context, one *photo) (bool, error) {
	return module.Change(ctx, s.database,
		`UPDATE azumi_journal SET looks = looks + 1 WHERE number = ? AND looks = ?`, one.number, one.looks)
}

func (s journalStore) annotate(ctx context.Context, number int64, note string) error {
	_, err := s.database.ExecContext(ctx, `UPDATE azumi_journal SET note = ? WHERE number = ?`, note, number)
	if err != nil {
		return fmt.Errorf("keep what is in a picture: %w", err)
	}

	return nil
}

// after is what was written in chat since the message with the number, up to the
// last most, oldest first.
func (s journalStore) after(ctx context.Context, chat messaging.Address, number int64, most int) ([]entry, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (entry, error) {
		var (
			one     entry
			seconds int64
		)

		err := rows.Scan(&one.number, &one.community, &one.name, &one.isForBot, &one.kind, &one.text, &one.note,
			&one.hasPicture, &seconds)
		one.at = time.Unix(seconds, 0)

		return one, err
	}, `
SELECT number, community, name, for_bot, kind, text, note, has_picture, at FROM (
    SELECT number, community, name, for_bot, kind, text, note, picture IS NOT NULL AS has_picture, at FROM azumi_journal
    WHERE chat = ? AND number > ? ORDER BY number DESC LIMIT ?
) ORDER BY number`, chat, number, most)
}

// amongThemselves is how many messages people wrote to each other in chat since the
// one with the number, and when the last of them was.
func (s journalStore) amongThemselves(ctx context.Context, chat messaging.Address, number int64) (int, time.Time, error) {
	var (
		count  int
		newest int64
	)

	err := s.database.QueryRowContext(ctx, `
SELECT count(*), coalesce(max(at), 0) FROM azumi_journal WHERE chat = ? AND number > ? AND NOT for_bot`,
		chat, number).Scan(&count, &newest)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("count what people wrote: %w", err)
	}

	return count, time.Unix(newest, 0), nil
}

// before is the number of the last message of chat that is older than at, or 0.
func (s journalStore) before(ctx context.Context, chat messaging.Address, at time.Time) (int64, error) {
	var number int64

	err := s.database.QueryRowContext(ctx, `SELECT coalesce(max(number), 0) FROM azumi_journal WHERE chat = ? AND at < ?`,
		chat, at.Unix()).Scan(&number)
	if err != nil {
		return 0, fmt.Errorf("look for a message: %w", err)
	}

	return number, nil
}

func (s journalStore) count(ctx context.Context, chat messaging.Address) (int, error) {
	var count int

	err := s.database.QueryRowContext(ctx, `SELECT count(*) FROM azumi_journal WHERE chat = ?`, chat).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count the messages of a chat: %w", err)
	}

	return count, nil
}

// picture is nil when the message is gone.
func (s journalStore) picture(ctx context.Context, number int64) ([]byte, error) {
	var data []byte

	err := s.database.QueryRowContext(ctx, `SELECT picture FROM azumi_journal WHERE number = ?`, number).Scan(&data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read a picture: %w", err)
	}

	return data, nil
}

func (s journalStore) deleteBefore(ctx context.Context, at time.Time) error {
	_, err := s.database.ExecContext(ctx, `DELETE FROM azumi_journal WHERE at < ?`, at.Unix())
	if err != nil {
		return fmt.Errorf("forget old messages: %w", err)
	}

	return nil
}

func deleteJournal(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_journal WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the messages of a chat: %w", err)
	}

	return nil
}
