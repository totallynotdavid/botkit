package telegram

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"fmt"

	"github.com/risinghq/botkit/telegram/internal/tables"
)

//go:embed internal/tables/schema.sql
var schema string

func openTables(ctx context.Context, database *sql.DB) (*tables.Queries, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the tables of telegram: %w", err)
	}

	return tables.New(database), nil
}
