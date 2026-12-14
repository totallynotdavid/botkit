package places

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

// community is empty for a place that belongs to none: a community itself, or a
// public channel.
const schema = `
CREATE TABLE IF NOT EXISTS places_made (
    place TEXT PRIMARY KEY,
    community TEXT NOT NULL,
    kind TEXT NOT NULL,
    name TEXT NOT NULL
);
`

// madePlace is a place the bot made.
type madePlace struct {
	address   messaging.Address
	community messaging.Address
	kind      string
	name      string
}

// store keeps which places the bot made, because it deletes no others.
type store struct {
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the table of made places: %w", err)
	}

	return &store{db: database}, nil
}

func (s *store) add(ctx context.Context, place madePlace) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO places_made (place, community, kind, name) VALUES (?, ?, ?, ?)`,
		place.address, place.community, place.kind, place.name)
	if err != nil {
		return fmt.Errorf("remember place %s: %w", place.address, err)
	}

	return nil
}

// within returns the places made in community and those that belong to none.
func (s *store) within(ctx context.Context, community messaging.Address) (made []madePlace, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT place, community, kind, name FROM places_made WHERE community IN ('', ?) ORDER BY name, place`,
		community)
	if err != nil {
		return nil, fmt.Errorf("list made places: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var place madePlace

		err = rows.Scan(&place.address, &place.community, &place.kind, &place.name)
		if err != nil {
			return nil, fmt.Errorf("read a made place: %w", err)
		}

		made = append(made, place)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read made places: %w", err)
	}

	return made, nil
}

func (s *store) forget(ctx context.Context, place messaging.Address) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM places_made WHERE place = ?`, place)
	if err != nil {
		return fmt.Errorf("forget place %s: %w", place, err)
	}

	return nil
}

// follow keeps a group with the community it is in, whose admins may delete it.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE places_made SET community = :target WHERE place = :chat AND community <> ''`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move a made place: %w", err)
	}

	return nil
}
