package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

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
