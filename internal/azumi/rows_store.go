package azumi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// This file is what the stores share. It names no table.

// countRows runs a query that answers with one number.
func countRows(ctx context.Context, database *sql.DB, query string, args ...any) (int, error) {
	var count int

	err := database.QueryRowContext(ctx, query, args...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count rows: %w", err)
	}

	return count, nil
}

// scanText reads a row of one text.
func scanText(rows *sql.Rows) (string, error) {
	var text string

	err := rows.Scan(&text)

	return text, err
}

// scanNumber reads a row of one number.
func scanNumber(rows *sql.Rows) (int64, error) {
	var number int64

	err := rows.Scan(&number)

	return number, err
}

// list is values as a query takes them, for json_each.
func list[T string | int64](values []T) string {
	if values == nil {
		return "[]" // A null would be one row, which NOT IN matches with nothing.
	}

	encoded, err := json.Marshal(values)
	if err != nil {
		panic(fmt.Sprintf("azumi: encode a list: %v", err)) // Neither type can fail.
	}

	return string(encoded)
}
