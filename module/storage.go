package module

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"

	"github.com/risinghq/botkit/module/internal/tables"
)

//go:embed internal/tables/schema.sql
var schema string

// openTables makes the tables that a bot has whatever its modules are.
func openTables(ctx context.Context, database *sql.DB) (*tables.Queries, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the tables of the bot: %w", err)
	}

	return tables.New(database), nil
}

// Together keeps all that write changes, or nothing when it fails.
func Together(ctx context.Context, database *sql.DB, write func(change *sql.Tx) error) error {
	change, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}

	err = write(change)
	if err != nil {
		return errors.Join(err, change.Rollback())
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// AddColumn gives a table of an older release a column it lacks. The names and
// the definition become part of the statement, so they must be constants.
func AddColumn(ctx context.Context, database *sql.DB, table, column, definition string) error {
	var present bool

	err := database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pragma_table_info(?) WHERE name = ?)`,
		table, column).Scan(&present)
	if err != nil {
		return fmt.Errorf("look for column %s.%s: %w", table, column, err)
	}

	if present {
		return nil
	}

	_, err = database.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, definition))
	if err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, column, err)
	}

	return nil
}

// RenameTable moves the data of a table of an older release to its new name. Call
// it before the schema creates the new table. The names become part of the
// statement, so they must be constants.
func RenameTable(ctx context.Context, database *sql.DB, old, current string) error {
	var due bool

	err := database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)
		AND NOT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, old, current).Scan(&due)
	if err != nil {
		return fmt.Errorf("look for table %s: %w", old, err)
	}

	if !due {
		return nil
	}

	_, err = database.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s RENAME TO %s`, old, current))
	if err != nil {
		return fmt.Errorf("rename table %s to %s: %w", old, current, err)
	}

	return nil
}
