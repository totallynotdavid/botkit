package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

// supportersStore is the only one that writes the supporters and who they are in the
// chats.
type supportersStore struct{ tables *tables.Store }

type supporter struct {
	id        int64
	name, via string
	// identities are who the supporter is in the chats, separated by commas.
	identities string
	// weight is how many points their vote is worth.
	weight int
	note   string
	since  time.Time
}

// all has the latest supporter first.
func (s supportersStore) all(ctx context.Context) ([]*supporter, error) {
	rows, err := s.tables.AllSupporters(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the supporters: %w", err)
	}

	tied, err := s.tables.AllIdentities(ctx)
	if err != nil {
		return nil, fmt.Errorf("list who the supporters are: %w", err)
	}

	identities := make(map[int64][]string, len(rows))
	for _, one := range tied {
		identities[one.Supporter] = append(identities[one.Supporter], one.Identity)
	}

	return each(rows, func(row *tables.Supporter) *supporter {
		return &supporter{
			id: row.ID, name: row.Name, via: row.Via, identities: strings.Join(identities[row.ID], ", "),
			weight: row.Weight, note: row.Note, since: time.Unix(row.Since, 0),
		}
	}), nil
}

// find returns the number of the supporter that person is, or 0.
func (s supportersStore) find(ctx context.Context, person messaging.Address) (int64, error) {
	found, err := s.tables.SupporterOf(ctx, identityOf(string(person)))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("look a supporter up: %w", err)
	}

	return found, nil
}

// identities are all that belong to supporters.
func (s supportersStore) identities(ctx context.Context) (map[string]bool, error) {
	all, err := s.tables.AllIdentities(ctx)
	if err != nil {
		return nil, fmt.Errorf("list who the supporters are: %w", err)
	}

	known := make(map[string]bool, len(all))
	for _, one := range all {
		known[one.Identity] = true
	}

	return known, nil
}

func (s supportersStore) create(ctx context.Context, own *supporter) error {
	return s.tables.Together(ctx, func(change *tables.Queries) error {
		number, err := change.AddSupporter(ctx, tables.AddSupporterParams{
			Name: own.name, Via: own.via, Weight: own.weight, Note: own.note, Since: own.since.Unix(),
		})
		if err != nil {
			return fmt.Errorf("add a supporter: %w", err)
		}

		return tie(ctx, change, number, identitiesIn(own.identities))
	})
}

// change keeps how and since when the supporter helped.
func (s supportersStore) change(ctx context.Context, row string, own *supporter) error {
	number := rowNumber(row)

	return s.tables.Together(ctx, func(change *tables.Queries) error {
		isThere, err := changed(change.ChangeSupporter(ctx, tables.ChangeSupporterParams{
			Name: own.name, Weight: own.weight, Note: own.note, ID: number,
		}))
		if err != nil {
			return fmt.Errorf("change a supporter: %w", err)
		}

		if !isThere {
			return messaging.Refuse("This supporter is not in the list any more.")
		}

		return tie(ctx, change, number, identitiesIn(own.identities))
	})
}

// tie leaves the supporter with exactly these identities. One that belonged to someone
// else moves here.
func tie(ctx context.Context, change *tables.Queries, number int64, identities []string) error {
	err := change.UntieIdentities(ctx, number)
	if err != nil {
		return fmt.Errorf("untie a supporter: %w", err)
	}

	for _, own := range identities {
		err = change.TieIdentity(ctx, tables.TieIdentityParams{Identity: own, Supporter: number})
		if err != nil {
			return fmt.Errorf("tie a supporter: %w", err)
		}
	}

	return nil
}

func (s supportersStore) remove(ctx context.Context, row string) error {
	err := s.tables.RemoveSupporter(ctx, rowNumber(row))
	if err != nil {
		return fmt.Errorf("remove a supporter: %w", err)
	}

	return nil
}
