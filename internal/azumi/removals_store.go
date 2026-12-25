package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// The log says who was warned or removed, who asked, or "" when the bot acted on its
// own, and why. Times are Unix seconds.
const removalsSchema = `
CREATE TABLE IF NOT EXISTS azumi_removals (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    on_request INTEGER NOT NULL,
    on_own INTEGER NOT NULL,
    warns_first INTEGER NOT NULL,
    warn_hours INTEGER NOT NULL,
    most INTEGER NOT NULL,
    note TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_removal_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    person TEXT NOT NULL,
    name TEXT NOT NULL,
    asked_by TEXT NOT NULL,
    outcome TEXT NOT NULL,
    why TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_removal_log_chat ON azumi_removal_log (chat, at);
`

// removalsStore is the only one that reads and writes the rules of each group, and the
// log of what the bot did.
type removalsStore struct{ database *sql.DB }

// ruled is a group with its rules.
type ruled struct {
	removalRules

	chat messaging.Address
}

func (s removalsStore) all(ctx context.Context) ([]ruled, error) {
	return s.query(ctx, `ORDER BY chat`)
}

// rulesOf returns the rules of chat, which are off where the operator set none.
func (s removalsStore) rulesOf(ctx context.Context, chat messaging.Address) (removalRules, error) {
	found, err := s.query(ctx, `WHERE chat = ?`, chat)
	if err != nil || len(found) == 0 {
		return removalRules{}, err
	}

	return found[0].removalRules, nil
}

func (s removalsStore) query(ctx context.Context, which string, args ...any) ([]ruled, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (ruled, error) {
		var one ruled

		err := rows.Scan(&one.chat, &one.On, &one.OnRequest, &one.OnOwn, &one.WarnFirst, &one.WarnHours, &one.Most, &one.Note)

		return one, err
	}, `SELECT chat, is_on, on_request, on_own, warns_first, warn_hours, most, note FROM azumi_removals `+which, args...)
}

// add refuses a group that is there already.
func (s removalsStore) add(ctx context.Context, chat messaging.Address, rules *removalRules) error {
	isNew, err := module.Change(ctx, s.database, `
INSERT INTO azumi_removals (chat, is_on, on_request, on_own, warns_first, warn_hours, most, note)
VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING`,
		chat, rules.On, rules.OnRequest, rules.OnOwn, rules.WarnFirst, rules.WarnHours, rules.Most, rules.Note)
	if err == nil && !isNew {
		return messaging.Refuse("That group is in the list already. Change it there.")
	}

	return err
}

// change refuses a group that is gone.
func (s removalsStore) change(ctx context.Context, chat messaging.Address, rules *removalRules) error {
	isThere, err := module.Change(ctx, s.database, `
UPDATE azumi_removals SET is_on = ?, on_request = ?, on_own = ?, warns_first = ?, warn_hours = ?, most = ?, note = ?
WHERE chat = ?`,
		rules.On, rules.OnRequest, rules.OnOwn, rules.WarnFirst, rules.WarnHours, rules.Most, rules.Note, chat)
	if err == nil && !isThere {
		return messaging.Refuse("That group is gone from the list.")
	}

	return err
}

// remove leaves the log as it is.
func (s removalsStore) remove(ctx context.Context, chat messaging.Address) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM azumi_removals WHERE chat = ?`, chat)

	return err
}

// decided is a line of the log.
type decided struct {
	id                          int64
	chat, person                messaging.Address
	name, askedBy, outcome, why string
	at                          time.Time
}

// record keeps what was done even when the bot is stopping, because it is done.
func (s removalsStore) record(ctx context.Context, one *decided) error {
	_, err := module.Change(context.WithoutCancel(ctx), s.database, `
INSERT INTO azumi_removal_log (chat, person, name, asked_by, outcome, why, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		one.chat, one.person, one.name, one.askedBy, one.outcome, one.why, one.at.Unix())

	return err
}

// log lists the last lines of all groups, the newest first.
func (s removalsStore) log(ctx context.Context, most int) ([]decided, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (decided, error) {
		var (
			one     decided
			seconds int64
		)

		err := rows.Scan(&one.id, &one.chat, &one.person, &one.name, &one.askedBy, &one.outcome, &one.why, &seconds)
		one.at = time.Unix(seconds, 0)

		return one, err
	}, `
SELECT id, chat, person, name, asked_by, outcome, why, at FROM azumi_removal_log ORDER BY id DESC LIMIT ?`, most)
}

// count is how often outcome happened in chat after since, to person or, when that is
// "", to anyone.
func (s removalsStore) count(
	ctx context.Context, chat, person messaging.Address, outcome string, since time.Time,
) (int, error) {
	return countRows(ctx, s.database, `
SELECT count(*) FROM azumi_removal_log
WHERE chat = ?1 AND outcome = ?2 AND at > ?3 AND (?4 = '' OR person = ?4)`, chat, outcome, since.Unix(), person)
}

func deleteRemovals(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	for _, statement := range []string{`DELETE FROM azumi_removals WHERE chat = ?`, `DELETE FROM azumi_removal_log WHERE chat = ?`} {
		_, err := change.ExecContext(ctx, statement, chat)
		if err != nil {
			return fmt.Errorf("delete the removals: %w", err)
		}
	}

	return nil
}
