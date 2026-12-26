package sheets

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"fmt"

	"github.com/risinghq/botkit/features/sheets/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

//go:embed internal/tables/schema.sql
var schema string

// store keeps which sheets each chat has, and their names there.
type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the table of sheets: %w", err)
	}

	return &store{queries: tables.New(database)}, nil
}

func (s *store) list(ctx context.Context, chat messaging.Address) ([]tables.SheetsOfRow, error) {
	found, err := s.queries.SheetsOf(ctx, chat)
	if err != nil {
		return nil, fmt.Errorf("list the sheets of a chat: %w", err)
	}

	return found, nil
}

func (s *store) all(ctx context.Context) ([]tables.Sheet, error) {
	found, err := s.queries.AllSheets(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the sheets: %w", err)
	}

	return found, nil
}

// connect gives chat a sheet, in place of the one with the same name.
func (s *store) connect(ctx context.Context, chat messaging.Address, name, sheet string) error {
	err := s.queries.ConnectSheet(ctx, tables.ConnectSheetParams{Chat: chat, Name: name, Sheet: sheet})
	if err != nil {
		return fmt.Errorf("connect a sheet: %w", err)
	}

	return nil
}

func (s *store) disconnect(ctx context.Context, chat messaging.Address, name string) error {
	err := s.queries.DisconnectSheet(ctx, tables.DisconnectSheetParams{Chat: chat, Name: name})
	if err != nil {
		return fmt.Errorf("disconnect a sheet: %w", err)
	}

	return nil
}

func (s *store) forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	err := s.queries.WithTx(change).ForgetSheetsOf(ctx, place)
	if err != nil {
		return fmt.Errorf("forget the sheets of a chat: %w", err)
	}

	return nil
}
