package tone

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"

	"github.com/risinghq/botkit/features/tone/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

type store struct {
	queries *tables.Queries
}

func openStore(ctx context.Context, database *sql.DB) (store, error) {
	// The assistant kept the tones in an older release.
	err := module.RenameTable(ctx, database, "assistant_tones", "tones")
	if err != nil {
		return store{}, err
	}

	_, err = database.ExecContext(ctx, schema)
	if err != nil {
		return store{}, fmt.Errorf("create the table of tones: %w", err)
	}

	return store{queries: tables.New(database)}, nil
}

// of is the tone of chat, or empty for the usual one.
func (s store) of(ctx context.Context, chat messaging.Address) (string, error) {
	tone, err := s.queries.ToneOf(ctx, chat)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read the tone of a chat: %w", err)
	}

	return tone, nil
}

func (s store) all(ctx context.Context) ([]tables.Tone, error) {
	chosen, err := s.queries.AllTones(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the tones: %w", err)
	}

	return chosen, nil
}

func (s store) save(ctx context.Context, chat messaging.Address, tone string) error {
	err := s.queries.SetTone(ctx, tables.SetToneParams{Chat: chat, Tone: tone})
	if err != nil {
		return fmt.Errorf("save the tone of a chat: %w", err)
	}

	return nil
}

func (s store) end(ctx context.Context, chat messaging.Address) error {
	err := s.queries.RemoveToneOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("end the tone of a chat: %w", err)
	}

	return nil
}

// forget is the OnDelete of the module.
func forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	return store{queries: tables.New(change)}.end(ctx, place)
}
