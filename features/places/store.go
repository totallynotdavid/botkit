package places

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"fmt"

	"github.com/risinghq/botkit/features/places/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// madePlace is a place the bot made.
type madePlace struct {
	address messaging.Address
	// community is "" for a place that belongs to none.
	community messaging.Address
	kind      string
	name      string
}

// store keeps which places the bot made, because it deletes no others.
type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the table of made places: %w", err)
	}

	return &store{queries: tables.New(database)}, nil
}

func (s *store) add(ctx context.Context, place madePlace) error {
	err := s.queries.AddPlace(ctx, tables.AddPlaceParams{
		Place: place.address, Community: place.community, Kind: place.kind, Name: place.name,
	})
	if err != nil {
		return fmt.Errorf("remember place %s: %w", place.address, err)
	}

	return nil
}

// within returns the places made in community and those that belong to none.
func (s *store) within(ctx context.Context, community messaging.Address) ([]madePlace, error) {
	rows, err := s.queries.PlacesWithin(ctx, community)
	if err != nil {
		return nil, fmt.Errorf("list made places: %w", err)
	}

	made := make([]madePlace, 0, len(rows))
	for _, row := range rows {
		made = append(made, madePlace{address: row.Place, community: row.Community, kind: row.Kind, name: row.Name})
	}

	return made, nil
}

// forget drops a place that is gone, whether alone or with its community.
func forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	err := tables.New(change).ForgetPlace(ctx, place)
	if err != nil {
		return fmt.Errorf("forget place %s: %w", place, err)
	}

	return nil
}

// follow keeps a group with the community it is in, whose admins may delete it.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	err := tables.New(change).MovePlace(ctx, tables.MovePlaceParams{Community: move.To, Place: move.Chat})
	if err != nil {
		return fmt.Errorf("move a made place: %w", err)
	}

	return nil
}
