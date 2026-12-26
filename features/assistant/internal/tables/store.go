// Package tables is what the assistant keeps in the database. sqlc writes its other
// Go files from schema.sql and the queries.
package tables

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"fmt"

	"github.com/risinghq/botkit/module"
)

//go:embed schema.sql
var schema string

// Store runs the queries, each on its own or several as one change.
type Store struct {
	*Queries

	database *sql.DB
}

// NewStore keeps the tables in database. Create makes them.
func NewStore(database *sql.DB) *Store {
	return &Store{Queries: New(database), database: database}
}

// Create makes the tables that are not there yet, and brings those of an older release
// up to date.
func (s *Store) Create(ctx context.Context) error {
	_, err := s.database.ExecContext(ctx, schema)
	if err != nil {
		return fmt.Errorf("create the tables: %w", err)
	}

	err = module.AddColumn(ctx, s.database, "assistant_exchanges", "asker", "TEXT NOT NULL DEFAULT ''")
	if err != nil {
		return fmt.Errorf("update the table of exchanges: %w", err)
	}

	err = module.AddColumn(ctx, s.database, "assistant_exchanges", "used", "TEXT NOT NULL DEFAULT '[]'")
	if err != nil {
		return fmt.Errorf("update the table of exchanges: %w", err)
	}

	return nil
}

// Together keeps all that run changes, or nothing when it fails.
func (s *Store) Together(ctx context.Context, run func(*Queries) error) error {
	change, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer change.Rollback() //nolint:errcheck // It does nothing after Commit.

	err = run(New(change))
	if err != nil {
		return err
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}
