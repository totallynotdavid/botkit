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

// A person has one reminder in a chat. every is minutes, or 0 for one that runs
// once, and runs counts how often it has started. Times are Unix seconds.
const remindersSchema = `
CREATE TABLE IF NOT EXISTS azumi_reminders (
    chat TEXT NOT NULL,
    person TEXT NOT NULL,
    community TEXT NOT NULL,
    is_group INTEGER NOT NULL,
    name TEXT NOT NULL,
    task TEXT NOT NULL,
    every INTEGER NOT NULL,
    times INTEGER NOT NULL,
    runs INTEGER NOT NULL,
    next_at INTEGER NOT NULL,
    PRIMARY KEY (chat, person)
);
CREATE INDEX IF NOT EXISTS azumi_reminders_next ON azumi_reminders (next_at);
`

// remindersStore is the only one that reads and writes the reminders.
type remindersStore struct{ database *sql.DB }

type reminder struct {
	chat, person, community messaging.Address
	isGroup                 bool
	name, task              string
	every                   time.Duration
	times, runs             int
	next                    time.Time
}

// all lists the next one first, as the others do.
func (s remindersStore) all(ctx context.Context) ([]reminder, error) {
	return s.query(ctx, `ORDER BY next_at, chat, person`)
}

func (s remindersStore) of(ctx context.Context, chat messaging.Address) ([]reminder, error) {
	return s.query(ctx, `WHERE chat = ? ORDER BY next_at, person`, chat)
}

// waiting leaves out those that run once and have started.
func (s remindersStore) waiting(ctx context.Context, chat messaging.Address) ([]reminder, error) {
	return s.query(ctx, `WHERE chat = ? AND (every > 0 OR runs = 0) ORDER BY next_at, person`, chat)
}

func (s remindersStore) due(ctx context.Context, now time.Time, most int) ([]reminder, error) {
	return s.query(ctx, `WHERE next_at <= ? ORDER BY next_at, chat, person LIMIT ?`, now.Unix(), most)
}

func (s remindersStore) query(ctx context.Context, which string, args ...any) ([]reminder, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (reminder, error) {
		var (
			one           reminder
			minutes, next int64
		)

		err := rows.Scan(&one.chat, &one.person, &one.community, &one.isGroup, &one.name, &one.task,
			&minutes, &one.times, &one.runs, &next)
		one.every, one.next = time.Duration(minutes)*time.Minute, time.Unix(next, 0)

		return one, err
	}, `SELECT chat, person, community, is_group, name, task, every, times, runs, next_at FROM azumi_reminders `+which, args...)
}

func (s remindersStore) count(ctx context.Context) (int, error) {
	return countRows(ctx, s.database, `SELECT count(*) FROM azumi_reminders`)
}

// save takes the place of the reminder that the person had in the chat.
func (s remindersStore) save(ctx context.Context, one *reminder) error {
	_, err := s.database.ExecContext(ctx, `
INSERT OR REPLACE INTO azumi_reminders (chat, person, community, is_group, name, task, every, times, runs, next_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		one.chat, one.person, one.community, one.isGroup, one.name, one.task,
		int64(one.every/time.Minute), one.times, one.runs, one.next.Unix())
	if err != nil {
		return fmt.Errorf("save a reminder: %w", err)
	}

	return nil
}

// claim writes that due has started. It reports false when someone changed or
// canceled it since it was read.
func (s remindersStore) claim(ctx context.Context, due, after *reminder, isLast bool) (bool, error) {
	const same = ` WHERE chat = ? AND person = ? AND next_at = ? AND task = ?`

	if isLast {
		return module.Change(ctx, s.database, `DELETE FROM azumi_reminders`+same,
			due.chat, due.person, due.next.Unix(), due.task)
	}

	return module.Change(ctx, s.database, `UPDATE azumi_reminders SET runs = ?, next_at = ?`+same,
		after.runs, after.next.Unix(), due.chat, due.person, due.next.Unix(), due.task)
}

// finish drops a reminder that has run, even when the bot is stopping. It goes by its
// time, because a reminder may set a new one for the same person as it runs.
func (s remindersStore) finish(ctx context.Context, ran *reminder) error {
	_, err := module.Change(context.WithoutCancel(ctx), s.database,
		`DELETE FROM azumi_reminders WHERE chat = ? AND person = ? AND next_at = ?`, ran.chat, ran.person, ran.next.Unix())

	return err
}

// remove reports whether the person had one.
func (s remindersStore) remove(ctx context.Context, chat, person messaging.Address) (bool, error) {
	return module.Change(ctx, s.database, `DELETE FROM azumi_reminders WHERE chat = ? AND person = ?`, chat, person)
}

// carryReminder leaves one alone that runs right now, because it would run again
// in the other chat.
func carryReminder(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	var isRunning, isTaken bool

	err := change.QueryRowContext(ctx, `
SELECT every = 0 AND runs > 0, EXISTS (SELECT 1 FROM azumi_reminders WHERE chat = :target AND person = :person)
FROM azumi_reminders WHERE chat = :source AND person = :person`,
		sql.Named("source", trip.From), sql.Named("target", trip.To), sql.Named("person", trip.Load)).Scan(&isRunning, &isTaken)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return module.ErrNoLoad
	case err != nil:
		return fmt.Errorf("find a reminder to carry: %w", err)
	case isRunning:
		return messaging.Refuse("The bot is carrying it out right now.")
	case isTaken:
		return messaging.Refuse("This person already has a reminder in the other chat.")
	}

	query := `UPDATE azumi_reminders SET chat = ?, community = ?, is_group = 1 WHERE chat = ? AND person = ?`
	if trip.IsCopy {
		query = `INSERT INTO azumi_reminders (chat, community, is_group, person, name, task, every, times, runs, next_at)
SELECT ?, ?, 1, person, name, task, every, times, runs, next_at FROM azumi_reminders WHERE chat = ? AND person = ?`
	}

	return module.CarryRow(ctx, change, query, trip.To, trip.Community, trip.From, trip.Load)
}

func moveReminders(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE azumi_reminders SET community = :target WHERE community = :source AND chat = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move the reminders of a chat: %w", err)
	}

	return nil
}

func deleteReminders(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_reminders WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the reminders of a chat: %w", err)
	}

	return nil
}
