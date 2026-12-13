package roles

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS offered_roles (
    community TEXT NOT NULL,
    role TEXT NOT NULL,
    PRIMARY KEY (community, role)
);
`

// store keeps the roles each community lets its members pick.
type store struct {
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create roles table: %w", err)
	}

	return &store{db: database}, nil
}

func (s *store) add(ctx context.Context, community, role bot.Address) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO offered_roles (community, role) VALUES (?, ?) ON CONFLICT DO NOTHING`, community, role)
	if err != nil {
		return fmt.Errorf("offer role %s: %w", role, err)
	}

	return nil
}

// remove reports whether role was on the list.
func (s *store) remove(ctx context.Context, community, role bot.Address) (bool, error) {
	removed, err := sqlite.Change(ctx, s.db,
		`DELETE FROM offered_roles WHERE community = ? AND role = ?`, community, role)
	if err != nil {
		return false, fmt.Errorf("withdraw role %s: %w", role, err)
	}

	return removed, nil
}

func (s *store) offered(ctx context.Context, community bot.Address) (roles []bot.Address, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT role FROM offered_roles WHERE community = ? ORDER BY rowid`, community)
	if err != nil {
		return nil, fmt.Errorf("list offered roles: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var role bot.Address

		err = rows.Scan(&role)
		if err != nil {
			return nil, fmt.Errorf("read offered role: %w", err)
		}

		roles = append(roles, role)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list offered roles: %w", err)
	}

	return roles, nil
}
