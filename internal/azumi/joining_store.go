package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// every is in minutes, and quiet_from and quiet_to are hours. upto is the number of
// the last message in the journal that the bot looked at. Times are Unix seconds, and 0
// is never. A saying is one time that the bot joined in.
const joiningSchema = `
CREATE TABLE IF NOT EXISTS azumi_joining (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    every INTEGER NOT NULL,
    fewest INTEGER NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    note TEXT NOT NULL,
    upto INTEGER NOT NULL,
    looked INTEGER NOT NULL DEFAULT 0,
    problem TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS azumi_sayings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_sayings_chat ON azumi_sayings (chat, id);
`

// keptSayings are for each chat, and more than the most that the bot says in a day,
// because the limit of a day counts them.
const keptSayings = 20

// joiningStore is the only one that reads and writes where the bot joins in, and what
// it said there.
type joiningStore struct{ database *sql.DB }

// joined is a group where the bot joins in.
type joined struct {
	unasked.Manners
	unasked.Seen

	chat    messaging.Address
	isOn    bool
	upto    int64
	problem string
}

// covers reports whether the bot joins in chat.
func (s joiningStore) covers(ctx context.Context, chat messaging.Address) (bool, error) {
	var joins bool

	err := s.database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM azumi_joining WHERE chat = ? AND is_on)`,
		chat).Scan(&joins)
	if err != nil {
		return false, fmt.Errorf("look whether the bot joins in: %w", err)
	}

	return joins, nil
}

func (s joiningStore) all(ctx context.Context) ([]joined, error) {
	return s.query(ctx, `ORDER BY chat`)
}

// on lists the group first that the bot looked at longest ago.
func (s joiningStore) on(ctx context.Context) ([]joined, error) {
	return s.query(ctx, `WHERE is_on ORDER BY looked, chat`)
}

func (s joiningStore) query(ctx context.Context, which string, args ...any) ([]joined, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (joined, error) {
		var (
			one    joined
			looked int64
		)

		err := rows.Scan(&one.chat, &one.isOn, &one.Every, &one.Fewest, &one.QuietFrom, &one.QuietTo, &one.Most, &one.Note,
			&one.upto, &looked, &one.problem)
		one.LookedAt = time.Unix(looked, 0)

		return one, err
	}, `
SELECT chat, is_on, every, fewest, quiet_from, quiet_to, most, note, upto, looked, problem FROM azumi_joining `+which, args...)
}

// add refuses a group that is there already.
func (s joiningStore) add(ctx context.Context, one *joined) error {
	isNew, err := module.Change(ctx, s.database, `
INSERT INTO azumi_joining (chat, is_on, every, fewest, quiet_from, quiet_to, most, note, upto)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING`,
		one.chat, one.isOn, one.Every, one.Fewest, one.QuietFrom, one.QuietTo, one.Most, one.Note, one.upto)
	if err == nil && !isNew {
		return messaging.Refuse("That group is in the list already. Change it there.")
	}

	return err
}

// change refuses a group that is gone. The upto of one only counts for a group that
// was off, and never goes back.
func (s joiningStore) change(ctx context.Context, one *joined) error {
	isThere, err := module.Change(ctx, s.database, `
UPDATE azumi_joining SET upto = CASE WHEN is_on THEN upto ELSE max(upto, ?) END,
    is_on = ?, every = ?, fewest = ?, quiet_from = ?, quiet_to = ?, most = ?, note = ?
WHERE chat = ?`,
		one.upto, one.isOn, one.Every, one.Fewest, one.QuietFrom, one.QuietTo, one.Most, one.Note, one.chat)
	if err == nil && !isThere {
		return messaging.Refuse("That group is gone from the list.")
	}

	return err
}

// claim moves looked to now. It reports false when another run was faster.
func (s joiningStore) claim(ctx context.Context, one *joined, now time.Time) (bool, error) {
	return module.Change(ctx, s.database, `UPDATE azumi_joining SET looked = ? WHERE chat = ? AND looked = ? AND is_on`,
		now.Unix(), one.chat, one.LookedAt.Unix())
}

// finish keeps what the bot said, if anything. People have it by now, so a stopping bot
// still writes it down.
func (s joiningStore) finish(ctx context.Context, chat messaging.Address, upto int64, said string, now time.Time) error {
	ctx = context.WithoutCancel(ctx)

	_, err := module.Change(ctx, s.database, `UPDATE azumi_joining SET upto = ?, problem = '' WHERE chat = ?`, upto, chat)
	if err != nil || said == "" {
		return err
	}

	_, err = module.Change(ctx, s.database, `INSERT INTO azumi_sayings (chat, text, at) VALUES (?, ?, ?)`,
		chat, said, now.Unix())
	if err != nil {
		return err
	}

	_, err = module.Change(ctx, s.database, `
DELETE FROM azumi_sayings WHERE chat = ?1 AND id NOT IN (
    SELECT id FROM azumi_sayings WHERE chat = ?1 ORDER BY id DESC LIMIT ?2
)`, chat, keptSayings)

	return err
}

// fail keeps why the bot could not join in, even when it is stopping.
func (s joiningStore) fail(ctx context.Context, chat messaging.Address, problem string) error {
	_, err := module.Change(context.WithoutCancel(ctx), s.database, `UPDATE azumi_joining SET problem = ? WHERE chat = ?`,
		problem, chat)

	return err
}

func (s joiningStore) remove(ctx context.Context, chat messaging.Address) error {
	change, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}

	defer change.Rollback() //nolint:errcheck // It does nothing after Commit.

	err = deleteJoining(ctx, change, chat)
	if err != nil {
		return err
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// saying is one time that the bot joined in.
type saying struct {
	id   int64
	chat messaging.Address
	text string
	at   time.Time
}

// sayings lists the last ones of all chats, the newest first.
func (s joiningStore) sayings(ctx context.Context, most int) ([]saying, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (saying, error) {
		var (
			one     saying
			seconds int64
		)

		err := rows.Scan(&one.id, &one.chat, &one.text, &seconds)
		one.at = time.Unix(seconds, 0)

		return one, err
	}, `SELECT id, chat, text, at FROM azumi_sayings ORDER BY id DESC LIMIT ?`, most)
}

func (s joiningStore) countSayings(ctx context.Context, chat messaging.Address, since time.Time) (int, error) {
	return countRows(ctx, s.database, `SELECT count(*) FROM azumi_sayings WHERE chat = ? AND at >= ?`, chat, since.Unix())
}

func deleteJoining(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	for _, statement := range []string{`DELETE FROM azumi_joining WHERE chat = ?`, `DELETE FROM azumi_sayings WHERE chat = ?`} {
		_, err := change.ExecContext(ctx, statement, chat)
		if err != nil {
			return fmt.Errorf("delete where the bot joins in: %w", err)
		}
	}

	return nil
}
