package moderation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// Times are Unix seconds.
const schema = `
CREATE TABLE IF NOT EXISTS warnings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    member TEXT NOT NULL,
    moderator TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_warnings ON warnings(community, member);

CREATE TABLE IF NOT EXISTS moderation_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    action TEXT NOT NULL,
    outcome TEXT NOT NULL,
    member TEXT NOT NULL,
    moderator TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_moderation_log ON moderation_log(community, action, outcome, created_at);
`

type warning struct {
	moderator messaging.Address
	reason    string
	at        time.Time
}

type auditEntry struct {
	community messaging.Address
	action    string
	outcome   string
	member    messaging.Address
	moderator messaging.Address
	reason    string
	at        time.Time
}

// store keeps the warnings and moderation audit log of each community.
type store struct {
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create moderation tables: %w", err)
	}

	return &store{db: database}, nil
}

func (s *store) warn(ctx context.Context, community, member messaging.Address, given warning) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO warnings (community, member, moderator, reason, created_at)
		VALUES (?, ?, ?, ?, ?)`, community, member, given.moderator, given.reason, given.at.Unix())
	if err != nil {
		return fmt.Errorf("save warning of %s: %w", member, err)
	}

	return nil
}

// unwarn removes the member's latest warning and reports whether there was one.
func (s *store) unwarn(ctx context.Context, community, member messaging.Address) (bool, error) {
	removed, err := sqlite.Change(ctx, s.db, `
		DELETE FROM warnings WHERE id =
			(SELECT id FROM warnings WHERE community = ? AND member = ? ORDER BY created_at DESC, id DESC LIMIT 1)`,
		community, member)
	if err != nil {
		return false, fmt.Errorf("remove warning of %s: %w", member, err)
	}

	return removed, nil
}

// warnings returns the member's warnings, oldest first.
func (s *store) warnings(ctx context.Context, community, member messaging.Address) (given []warning, err error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT moderator, reason, created_at FROM warnings
		WHERE community = ? AND member = ? ORDER BY created_at, id`, community, member)
	if err != nil {
		return nil, fmt.Errorf("list warnings of %s: %w", member, err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var (
			entry     warning
			createdAt int64
		)

		err = rows.Scan(&entry.moderator, &entry.reason, &createdAt)
		if err != nil {
			return nil, fmt.Errorf("read warning of %s: %w", member, err)
		}

		entry.at = time.Unix(createdAt, 0)
		given = append(given, entry)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list warnings of %s: %w", member, err)
	}

	return given, nil
}

func (s *store) audit(ctx context.Context, entry auditEntry) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO moderation_log (community, action, outcome, member, moderator, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		entry.community, entry.action, entry.outcome, entry.member, entry.moderator, entry.reason, entry.at.Unix())
	if err != nil {
		return fmt.Errorf("write moderation audit log: %w", err)
	}

	return nil
}

func (s *store) hasWarningSince(
	ctx context.Context, community, member messaging.Address, since time.Time,
) (bool, error) {
	var count int

	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM warnings
		WHERE community = ? AND member = ? AND created_at >= ?`,
		community, member, since.Unix()).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check recent warning for %s: %w", member, err)
	}

	return count > 0, nil
}

func (s *store) kicksSince(ctx context.Context, community messaging.Address, since time.Time) (int, error) {
	var count int

	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM moderation_log
		WHERE community = ? AND action = ? AND outcome = ? AND created_at >= ?`,
		community, actionKick, outcomeOK, since.Unix()).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count recent kicks: %w", err)
	}

	return count, nil
}
