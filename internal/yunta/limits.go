package yunta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// A call is one use of what is limited, of the kind that says what. Times are Unix
// milliseconds.
const limitsSchema = `
CREATE TABLE IF NOT EXISTS yunta_calls (
    person TEXT NOT NULL,
    kind TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS yunta_calls_person ON yunta_calls (person, kind, at);
CREATE TABLE IF NOT EXISTS yunta_quotas (
    person TEXT PRIMARY KEY,
    per_minute INTEGER NOT NULL,
    note TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);
`

const (
	callAnswer = "answer"
	callNotice = "notice"

	// keepCalls is no shorter than the longest window of a limit.
	keepCalls = time.Hour
)

// limits keep one person from taking all of the bot. They count across chats, and
// over the last minute rather than by the clock.
type limits struct {
	database   *sql.DB
	supporters supporters
	// perMinute is for those without a quota of their own, and forSupporters for the
	// supporters among them.
	perMinute, forSupporters int
}

// refused is a question over the limit.
type refused struct {
	limit int
	wait  time.Duration
	// isFirst is set for the first in a minute, the only one that gets an answer.
	isFirst bool
}

func (r refused) String() string {
	seconds := max(int((r.wait+time.Second-1)/time.Second), 1)

	return fmt.Sprintf("That is over your limit of %s a minute. Try again in %s.",
		counted(r.limit, "message"), counted(seconds, "second"))
}

func counted(count int, what string) string {
	if count == 1 {
		return "1 " + what
	}

	return fmt.Sprintf("%d %ss", count, what)
}

// ask counts a question of person, or returns why it is over the limit.
func (l limits) ask(ctx context.Context, person messaging.Address, now time.Time) (*refused, error) {
	limit, err := l.of(ctx, person)
	if err != nil {
		return nil, err
	}

	wait, err := l.spend(ctx, person, callAnswer, now, limit, time.Minute)
	if err != nil || wait == 0 {
		return nil, err
	}

	told, err := l.spend(ctx, person, callNotice, now, 1, time.Minute)
	if err != nil {
		return nil, err
	}

	return &refused{limit: limit, wait: wait, isFirst: told == 0}, nil
}

// of is how many questions a minute person may ask.
func (l limits) of(ctx context.Context, person messaging.Address) (int, error) {
	var own int

	err := l.database.QueryRowContext(ctx, `SELECT per_minute FROM yunta_quotas WHERE person = ?`, person).Scan(&own)
	if err == nil {
		return own, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("read a quota: %w", err)
	}

	supporter, err := l.supporters.find(ctx, person)

	return l.usual(supporter != 0), err
}

// usual is the limit of someone without a quota.
func (l limits) usual(isSupporter bool) int {
	if isSupporter {
		return l.forSupporters
	}

	return l.perMinute
}

// spend counts a call and returns 0, or how long until person may make the next one
// when limit of them are in the window that ends now.
func (l limits) spend(
	ctx context.Context, person messaging.Address, kind string, now time.Time, limit int, window time.Duration,
) (time.Duration, error) {
	since := now.Add(-window).UnixMilli()

	// One statement, so that two messages at once cannot both be the last allowed.
	isCounted, err := module.Change(ctx, l.database, `
INSERT INTO yunta_calls (person, kind, at)
SELECT ?1, ?2, ?3
WHERE (SELECT COUNT(*) FROM yunta_calls WHERE person = ?1 AND kind = ?2 AND at > ?4) < ?5`,
		person, kind, now.UnixMilli(), since, limit)
	if err != nil {
		return 0, fmt.Errorf("count a call: %w", err)
	}

	if isCounted {
		return 0, nil
	}

	// The next call fits once this one leaves the window.
	var blocking int64

	err = l.database.QueryRowContext(ctx, `
SELECT at FROM yunta_calls WHERE person = ? AND kind = ? AND at > ? ORDER BY at DESC LIMIT 1 OFFSET ?`,
		person, kind, since, limit-1).Scan(&blocking)
	if err != nil {
		return 0, fmt.Errorf("read the calls of a person: %w", err)
	}

	return max(time.UnixMilli(blocking).Add(window).Sub(now), time.Millisecond), nil
}

func (l limits) prune(ctx context.Context, _ messaging.Transport, now time.Time) error {
	_, err := l.database.ExecContext(ctx, `DELETE FROM yunta_calls WHERE at <= ?`, now.Add(-keepCalls).UnixMilli())
	if err != nil {
		return fmt.Errorf("forget old calls: %w", err)
	}

	return nil
}
