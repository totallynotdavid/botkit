package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// A call is one use of what is limited, of the kind that says what. Times are Unix
// milliseconds.
const limitsSchema = `
CREATE TABLE IF NOT EXISTS azumi_calls (
    person TEXT NOT NULL,
    kind TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_calls_person ON azumi_calls (person, kind, at);
CREATE TABLE IF NOT EXISTS azumi_quotas (
    person TEXT PRIMARY KEY,
    per_minute INTEGER NOT NULL,
    note TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);
`

// limitsStore is the only one that reads and writes the calls and the quotas.
type limitsStore struct{ database *sql.DB }

// quota is a limit that the operator gave to one person.
type quota struct {
	person    messaging.Address
	perMinute int
	note      string
}

func (s limitsStore) quotas(ctx context.Context) ([]quota, error) {
	return s.query(ctx, ``)
}

// quotaOf is nil for a person without one.
func (s limitsStore) quotaOf(ctx context.Context, person messaging.Address) (*quota, error) {
	found, err := s.query(ctx, `WHERE person = ?`, person)
	if err != nil || len(found) == 0 {
		return nil, err
	}

	return &found[0], nil
}

func (s limitsStore) query(ctx context.Context, which string, args ...any) ([]quota, error) {
	found, err := module.Read(ctx, s.database, func(rows *sql.Rows) (quota, error) {
		var own quota

		err := rows.Scan(&own.person, &own.perMinute, &own.note)

		return own, err
	}, `SELECT person, per_minute, note FROM azumi_quotas `+which, args...)
	if err != nil {
		return nil, fmt.Errorf("read the quotas: %w", err)
	}

	return found, nil
}

func (s limitsStore) set(ctx context.Context, own quota, now time.Time) error {
	_, err := s.database.ExecContext(ctx,
		`INSERT OR REPLACE INTO azumi_quotas (person, per_minute, note, updated_at) VALUES (?, ?, ?, ?)`,
		own.person, own.perMinute, own.note, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("save a quota: %w", err)
	}

	return nil
}

func (s limitsStore) unset(ctx context.Context, person messaging.Address) error {
	_, err := s.database.ExecContext(ctx, `DELETE FROM azumi_quotas WHERE person = ?`, person)
	if err != nil {
		return fmt.Errorf("drop a quota: %w", err)
	}

	return nil
}

// spend counts a call, unless person made limit of them after since already. It is one
// statement, so that two messages at once cannot both be the last allowed.
func (s limitsStore) spend(
	ctx context.Context, person messaging.Address, kind string, now, since time.Time, limit int,
) (bool, error) {
	isCounted, err := module.Change(ctx, s.database, `
INSERT INTO azumi_calls (person, kind, at)
SELECT ?1, ?2, ?3
WHERE (SELECT COUNT(*) FROM azumi_calls WHERE person = ?1 AND kind = ?2 AND at > ?4) < ?5`,
		person, kind, now.UnixMilli(), since.UnixMilli(), limit)
	if err != nil {
		return false, fmt.Errorf("count a call: %w", err)
	}

	return isCounted, nil
}

// lastButOf is when person made the call before the newest count of them, looking only
// at those after since.
func (s limitsStore) lastButOf(
	ctx context.Context, person messaging.Address, kind string, since time.Time, count int,
) (time.Time, error) {
	var millis int64

	err := s.database.QueryRowContext(ctx, `
SELECT at FROM azumi_calls WHERE person = ? AND kind = ? AND at > ? ORDER BY at DESC LIMIT 1 OFFSET ?`,
		person, kind, since.UnixMilli(), count).Scan(&millis)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the calls of a person: %w", err)
	}

	return time.UnixMilli(millis), nil
}

func (s limitsStore) deleteBefore(ctx context.Context, at time.Time) error {
	_, err := s.database.ExecContext(ctx, `DELETE FROM azumi_calls WHERE at <= ?`, at.UnixMilli())
	if err != nil {
		return fmt.Errorf("forget old calls: %w", err)
	}

	return nil
}
