package module

import (
	"context"
	"database/sql"
	"fmt"
)

// Read returns what scan makes of each row that the query finds.
func Read[T any](
	ctx context.Context, database *sql.DB, scan func(*sql.Rows) (T, error), query string, args ...any,
) ([]T, error) {
	rows, err := database.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}

	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var found []T

	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("read a row: %w", err)
		}

		found = append(found, item)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the rows: %w", err)
	}

	return found, nil
}

// Change runs a statement that writes and reports whether it changed a row.
func Change(ctx context.Context, database *sql.DB, query string, args ...any) (bool, error) {
	result, err := database.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("write: %w", err)
	}

	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count changed rows: %w", err)
	}

	return count > 0, nil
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
