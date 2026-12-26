package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/board"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// A row is a group that hears how the project stands. quiet_from and quiet_to are
// hours, and ends is when the bot stops. position, votes and gap are what it said the
// last time, where position 0 is never. told is how often it did on day. cheers has a
// line for each. Times are Unix seconds, and 0 is never.
const leaderboardSchema = `
CREATE TABLE IF NOT EXISTS azumi_leaderboard (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    pattern TEXT NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    only_news INTEGER NOT NULL,
    picture INTEGER NOT NULL,
    language TEXT NOT NULL,
    note TEXT NOT NULL,
    ends INTEGER NOT NULL,
    looked INTEGER NOT NULL,
    position INTEGER NOT NULL DEFAULT 0,
    votes INTEGER NOT NULL DEFAULT 0,
    gap INTEGER NOT NULL DEFAULT 0,
    day TEXT NOT NULL DEFAULT '',
    told INTEGER NOT NULL DEFAULT 0,
    sent INTEGER NOT NULL DEFAULT 0,
    cheers TEXT NOT NULL DEFAULT '',
    problem TEXT NOT NULL DEFAULT ''
);
`

// leaderboardStore is the only one that reads and writes who hears of the board, and
// what they heard.
type leaderboardStore struct{ database *sql.DB }

// watch is a group that hears how the project stands.
type watch struct {
	unasked.Quiet

	chat               messaging.Address
	isOn               bool
	pattern            string
	most               int
	onlyNews, picture  bool
	language, note     string
	ends, looked, sent time.Time
	last               board.Mark
	day                string
	told               int
	cheers             []string
	problem            string
}

func (s leaderboardStore) all(ctx context.Context) ([]watch, error) {
	return s.query(ctx, `ORDER BY chat`)
}

func (s leaderboardStore) on(ctx context.Context) ([]watch, error) {
	return s.query(ctx, `WHERE is_on ORDER BY chat`)
}

// of refuses a group that is gone.
func (s leaderboardStore) of(ctx context.Context, chat messaging.Address) (*watch, error) {
	found, err := s.query(ctx, `WHERE chat = ?`, chat)
	if err != nil {
		return nil, err
	}

	if len(found) == 0 {
		return nil, errWatchGone()
	}

	return &found[0], nil
}

func (s leaderboardStore) query(ctx context.Context, which string, args ...any) ([]watch, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (watch, error) {
		var (
			one                watch
			ends, looked, sent int64
			cheers             string
		)

		err := rows.Scan(&one.chat, &one.isOn, &one.pattern, &one.QuietFrom, &one.QuietTo, &one.most, &one.onlyNews,
			&one.picture, &one.language, &one.note, &ends, &looked, &one.last.Position, &one.last.Votes, &one.last.Gap,
			&one.day, &one.told, &sent, &cheers, &one.problem)
		one.ends, one.looked, one.sent = time.Unix(ends, 0), time.Unix(looked, 0), time.Unix(sent, 0)

		if cheers != "" {
			one.cheers = strings.Split(cheers, "\n")
		}

		return one, err
	}, `
SELECT chat, is_on, pattern, quiet_from, quiet_to, most, only_news, picture, language, note, ends, looked,
    position, votes, gap, day, told, sent, cheers, problem
FROM azumi_leaderboard `+which, args...)
}

// add refuses a group that is there already.
func (s leaderboardStore) add(ctx context.Context, one *watch) error {
	isNew, err := module.Change(ctx, s.database, `
INSERT INTO azumi_leaderboard
    (chat, is_on, pattern, quiet_from, quiet_to, most, only_news, picture, language, note, ends, looked)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING`,
		one.chat, one.isOn, one.pattern, one.QuietFrom, one.QuietTo, one.most, one.onlyNews, one.picture,
		one.language, one.note, one.ends.Unix(), one.looked.Unix())
	if err == nil && !isNew {
		return messaging.Refuse("That group is in the list already. Change it there.")
	}

	return err
}

// change keeps what the group last heard, so that saving does not repeat it. It refuses
// a group that is gone.
func (s leaderboardStore) change(ctx context.Context, one *watch) error {
	isThere, err := module.Change(ctx, s.database, `
UPDATE azumi_leaderboard SET is_on = ?, pattern = ?, quiet_from = ?, quiet_to = ?, most = ?, only_news = ?, picture = ?,
    language = ?, note = ?, ends = ?, looked = ?, problem = ''
WHERE chat = ?`,
		one.isOn, one.pattern, one.QuietFrom, one.QuietTo, one.most, one.onlyNews, one.picture,
		one.language, one.note, one.ends.Unix(), one.looked.Unix(), one.chat)
	if err == nil && !isThere {
		return errWatchGone()
	}

	return err
}

func errWatchGone() error { return messaging.Refuse("That group is gone from the list.") }

// claim moves looked to now. It reports false when another run was faster.
func (s leaderboardStore) claim(ctx context.Context, one *watch, now time.Time) (bool, error) {
	return module.Change(ctx, s.database,
		`UPDATE azumi_leaderboard SET looked = ? WHERE chat = ? AND looked = ? AND is_on`, now.Unix(), one.chat, one.looked.Unix())
}

// finish keeps what the group heard. It has it by now, so a stopping bot still writes
// it down.
func (s leaderboardStore) finish(ctx context.Context, one *watch) error {
	_, err := module.Change(context.WithoutCancel(ctx), s.database, `
UPDATE azumi_leaderboard SET position = ?, votes = ?, gap = ?, day = ?, told = ?, sent = ?, cheers = ?, problem = ''
WHERE chat = ?`,
		one.last.Position, one.last.Votes, one.last.Gap, one.day, one.told, one.sent.Unix(), strings.Join(one.cheers, "\n"), one.chat)

	return err
}

// keepProblem keeps why the bot could not tell a group, or "" when it could, even when
// it is stopping.
func (s leaderboardStore) keepProblem(ctx context.Context, chat messaging.Address, problem string) error {
	_, err := module.Change(context.WithoutCancel(ctx), s.database,
		`UPDATE azumi_leaderboard SET problem = ? WHERE chat = ?`, problem, chat)

	return err
}

func (s leaderboardStore) remove(ctx context.Context, chat messaging.Address) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM azumi_leaderboard WHERE chat = ?`, chat)

	return err
}

func deleteWatch(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_leaderboard WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete who hears of the leaderboard: %w", err)
	}

	return nil
}
