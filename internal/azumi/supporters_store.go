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

// Times are Unix seconds.
const supportersSchema = `
CREATE TABLE IF NOT EXISTS azumi_supporters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    via TEXT NOT NULL,
    weight INTEGER NOT NULL,
    note TEXT NOT NULL,
    since INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_identities (
    identity TEXT PRIMARY KEY,
    supporter INTEGER NOT NULL REFERENCES azumi_supporters (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS azumi_identities_supporter ON azumi_identities (supporter);
`

// supportersStore is the only one that writes the supporters and who they are in the
// chats.
type supportersStore struct{ database *sql.DB }

type supporter struct {
	id        int64
	name, via string
	// identities are who the supporter is in the chats, separated by commas.
	identities string
	// weight is how many points their vote is worth.
	weight int
	note   string
	since  time.Time
}

// all has the latest supporter first.
func (s supportersStore) all(ctx context.Context) ([]*supporter, error) {
	all, err := module.Read(ctx, s.database, func(rows *sql.Rows) (*supporter, error) {
		var (
			one   supporter
			since int64
		)

		err := rows.Scan(&one.id, &one.name, &one.via, &one.weight, &one.note, &since, &one.identities)
		one.since = time.Unix(since, 0)

		return &one, err
	}, `
SELECT id, name, via, weight, note, since,
       coalesce((SELECT group_concat(identity, ', ' ORDER BY identity) FROM azumi_identities WHERE supporter = id), '')
FROM azumi_supporters ORDER BY since DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list the supporters: %w", err)
	}

	return all, nil
}

// find returns the number of the supporter that person is, or 0.
func (s supportersStore) find(ctx context.Context, person messaging.Address) (int64, error) {
	var found int64

	err := s.database.QueryRowContext(ctx,
		`SELECT supporter FROM azumi_identities WHERE identity = ?`, identityOf(string(person))).Scan(&found)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("look a supporter up: %w", err)
	}

	return found, nil
}

// identities are all that belong to supporters.
func (s supportersStore) identities(ctx context.Context) (map[string]bool, error) {
	all, err := module.Read(ctx, s.database, scanText, `SELECT identity FROM azumi_identities`)
	if err != nil {
		return nil, fmt.Errorf("list who the supporters are: %w", err)
	}

	known := make(map[string]bool, len(all))
	for _, one := range all {
		known[one] = true
	}

	return known, nil
}

func (s supportersStore) create(ctx context.Context, own *supporter) error {
	return s.save(ctx, own, `
INSERT INTO azumi_supporters (name, via, weight, note, since) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		own.name, own.via, own.weight, own.note, own.since.Unix())
}

// change keeps how and since when the supporter helped.
func (s supportersStore) change(ctx context.Context, number string, own *supporter) error {
	return s.save(ctx, own, `
UPDATE azumi_supporters SET name = ?, weight = ?, note = ? WHERE id = ? RETURNING id`,
		own.name, own.weight, own.note, number)
}

// save runs query, which returns the number of the supporter, and ties the
// identities to it.
func (s supportersStore) save(ctx context.Context, own *supporter, query string, args ...any) error {
	change, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("start to save a supporter: %w", err)
	}
	defer change.Rollback() //nolint:errcheck // it does nothing after the commit.

	var number int64

	err = change.QueryRowContext(ctx, query, args...).Scan(&number)
	if errors.Is(err, sql.ErrNoRows) {
		return messaging.Refuse("This supporter is not in the list any more.")
	}

	if err != nil {
		return fmt.Errorf("save a supporter: %w", err)
	}

	err = tie(ctx, change, number, identitiesIn(own.identities))
	if err != nil {
		return err
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("finish saving a supporter: %w", err)
	}

	return nil
}

// tie leaves the supporter with exactly these identities. One that belonged to someone
// else moves here.
func tie(ctx context.Context, change *sql.Tx, number int64, identities []string) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_identities WHERE supporter = ?`, number)
	if err != nil {
		return fmt.Errorf("untie a supporter: %w", err)
	}

	for _, own := range identities {
		_, err = change.ExecContext(ctx, `INSERT OR REPLACE INTO azumi_identities (identity, supporter) VALUES (?, ?)`, own, number)
		if err != nil {
			return fmt.Errorf("tie a supporter: %w", err)
		}
	}

	return nil
}

func (s supportersStore) remove(ctx context.Context, number string) error {
	_, err := s.database.ExecContext(ctx, `DELETE FROM azumi_supporters WHERE id = ?`, number)
	if err != nil {
		return fmt.Errorf("remove a supporter: %w", err)
	}

	return nil
}
