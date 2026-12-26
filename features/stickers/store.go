package stickers

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"

	"github.com/risinghq/botkit/features/stickers/internal/tables"
	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// store keeps stickers by the shelf they are on, which is a community or a direct
// chat, and their name there.
type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the table of stickers: %w", err)
	}

	err = errors.Join(
		module.AddColumn(ctx, database, "stickers", "sound", "BLOB"),
		module.AddColumn(ctx, database, "stickers", "sound_seconds", "INTEGER NOT NULL DEFAULT 0"),
	)
	if err != nil {
		return nil, fmt.Errorf("give the stickers a sound: %w", err)
	}

	return &store{queries: tables.New(database)}, nil
}

func (s *store) names(ctx context.Context, shelf messaging.Address) ([]string, error) {
	names, err := s.queries.NamesIn(ctx, shelf)
	if err != nil {
		return nil, fmt.Errorf("read the names of the stickers: %w", err)
	}

	return names, nil
}

func (s *store) all(ctx context.Context) ([]tables.AllStickersRow, error) {
	found, err := s.queries.AllStickers(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the stickers: %w", err)
	}

	return found, nil
}

// find fails with sql.ErrNoRows when no sticker has the name.
func (s *store) find(ctx context.Context, shelf messaging.Address, name string) (messaging.Sticker, error) {
	row, err := s.queries.FindSticker(ctx, tables.FindStickerParams{Community: shelf, Name: name})
	if err != nil {
		return messaging.Sticker{}, fmt.Errorf("read a sticker: %w", err)
	}

	found := messaging.Sticker{Data: row.Data, Animated: row.Animated}
	if len(row.Sound) > 0 {
		found.Sound = &messaging.Audio{Data: row.Sound, MIME: media.OpusMIME, Seconds: row.SoundSeconds}
	}

	return found, nil
}

// keeper is who kept a sticker. It fails with sql.ErrNoRows when none has the name.
func (s *store) keeper(ctx context.Context, shelf messaging.Address, name string) (messaging.Address, error) {
	person, err := s.queries.KeeperOf(ctx, tables.KeeperOfParams{Community: shelf, Name: name})
	if err != nil {
		return "", fmt.Errorf("read who kept a sticker: %w", err)
	}

	return person, nil
}

// keep reports false when the shelf has a sticker of that name.
func (s *store) keep(
	ctx context.Context, shelf, person messaging.Address, name string, sticker messaging.Sticker,
) (bool, error) {
	var sound messaging.Audio
	if sticker.Sound != nil {
		sound = *sticker.Sound
	}

	count, err := s.queries.KeepSticker(ctx, tables.KeepStickerParams{
		Community: shelf, Name: name, Person: person, Animated: sticker.Animated, Data: sticker.Data,
		Sound: sound.Data, SoundSeconds: sound.Seconds,
	})
	if err != nil {
		return false, fmt.Errorf("keep a sticker: %w", err)
	}

	return count > 0, nil
}

func (s *store) remove(ctx context.Context, shelf messaging.Address, name string) error {
	err := s.queries.RemoveSticker(ctx, tables.RemoveStickerParams{Community: shelf, Name: name})
	if err != nil {
		return fmt.Errorf("remove a sticker: %w", err)
	}

	return nil
}

// move takes along the stickers of a chat that was a community of its own.
func (s *store) move(ctx context.Context, change *sql.Tx, moved module.Move) error {
	if moved.From != moved.Chat {
		return nil
	}

	err := s.queries.WithTx(change).MoveStickers(ctx, tables.MoveStickersParams{Target: moved.To, Source: moved.From})
	if err != nil {
		return fmt.Errorf("move the stickers of a chat: %w", err)
	}

	return s.forget(ctx, change, moved.From)
}

func (s *store) forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	err := s.queries.WithTx(change).RemoveStickersOf(ctx, place)
	if err != nil {
		return fmt.Errorf("delete the stickers of a community: %w", err)
	}

	return nil
}
