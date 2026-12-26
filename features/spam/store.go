package spam

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/risinghq/botkit/features/spam/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

type store struct {
	queries *tables.Queries
}

// removal is one message removed as spam.
type removal struct {
	id              int64
	community, user messaging.Address
	name, reason    string
	text            string
	at              time.Time
}

func openStore(ctx context.Context, database *sql.DB) (store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return store{}, fmt.Errorf("create spam tables: %w", err)
	}

	return store{queries: tables.New(database)}, nil
}

func (s store) join(ctx context.Context, community, user messaging.Address) error {
	err := s.queries.AddNewcomer(ctx, tables.AddNewcomerParams{Community: community, User: user})
	if err != nil {
		return fmt.Errorf("keep a newcomer: %w", err)
	}

	return nil
}

func (s store) keep(ctx context.Context, community, user messaging.Address) error {
	err := s.queries.CountMessage(ctx, tables.CountMessageParams{Community: community, User: user, Most: newcomerMessages})
	if err != nil {
		return fmt.Errorf("count a message of a newcomer: %w", err)
	}

	return nil
}

func (s store) isNewcomer(ctx context.Context, community, user messaging.Address) (bool, error) {
	count, err := s.queries.CountNewcomers(ctx,
		tables.CountNewcomersParams{Community: community, User: user, Most: newcomerMessages})
	if err != nil {
		return false, fmt.Errorf("look for a newcomer: %w", err)
	}

	return count > 0, nil
}

func (s store) record(ctx context.Context, entry removal) error {
	err := s.queries.AddRemoval(ctx, tables.AddRemovalParams{
		Community: entry.community, User: entry.user, Name: entry.name, Reason: entry.reason, Text: entry.text,
		At: entry.at.Unix(),
	})
	if err != nil {
		return fmt.Errorf("record a removal: %w", err)
	}

	return nil
}

// removals counts what was removed from user since then.
func (s store) removals(ctx context.Context, community, user messaging.Address, since time.Time) (int, error) {
	count, err := s.queries.CountRemovals(ctx,
		tables.CountRemovalsParams{Community: community, User: user, Since: since.Unix()})
	if err != nil {
		return 0, fmt.Errorf("count removals: %w", err)
	}

	return int(count), nil
}

func (s store) latest(ctx context.Context, most int64) ([]removal, error) {
	rows, err := s.queries.LatestRemovals(ctx, most)
	if err != nil {
		return nil, fmt.Errorf("read removals: %w", err)
	}

	found := make([]removal, 0, len(rows))
	for _, row := range rows {
		found = append(found, removal{
			id: row.ID, name: row.Name, reason: row.Reason, text: row.Text, at: time.Unix(row.At, 0),
		})
	}

	return found, nil
}

func (s store) addSample(ctx context.Context, community messaging.Address, text string) error {
	err := s.queries.AddSample(ctx, tables.AddSampleParams{Community: community, Text: text})
	if err != nil {
		return fmt.Errorf("keep a sample: %w", err)
	}

	return nil
}

func (s store) isSample(ctx context.Context, community messaging.Address, text string) (bool, error) {
	count, err := s.queries.CountSamples(ctx, tables.CountSamplesParams{Community: community, Text: text})
	if err != nil {
		return false, fmt.Errorf("look for a sample: %w", err)
	}

	return count > 0, nil
}

// allow forgets the sample that matches the removal in row.
func (s store) allow(ctx context.Context, row string) error {
	id, err := strconv.ParseInt(row, 10, 64)
	if err != nil {
		return fmt.Errorf("read the number of a removal: %w", err)
	}

	removed, err := s.queries.Removal(ctx, id)
	if err != nil {
		return fmt.Errorf("find the removal: %w", err)
	}

	err = s.queries.RemoveSample(ctx,
		tables.RemoveSampleParams{Community: removed.Community, Text: normalize(removed.Text)})
	if err != nil {
		return fmt.Errorf("forget a sample: %w", err)
	}

	return nil
}

func (s store) addWord(ctx context.Context, community messaging.Address, word string) error {
	err := s.queries.AddWord(ctx, tables.AddWordParams{Community: community, Word: word})
	if err != nil {
		return fmt.Errorf("block a word: %w", err)
	}

	return nil
}

// removeWord reports whether the word was blocked.
func (s store) removeWord(ctx context.Context, community messaging.Address, word string) (bool, error) {
	count, err := s.queries.RemoveWord(ctx, tables.RemoveWordParams{Community: community, Word: word})
	if err != nil {
		return false, fmt.Errorf("allow a word: %w", err)
	}

	return count > 0, nil
}

func (s store) words(ctx context.Context, community messaging.Address) ([]string, error) {
	found, err := s.queries.WordsOf(ctx, community)
	if err != nil {
		return nil, fmt.Errorf("read blocked words: %w", err)
	}

	return found, nil
}

// move takes along what a community that joined another kept.
func (s store) move(ctx context.Context, change *sql.Tx, moved module.Move) error {
	if moved.From != moved.Chat {
		return nil
	}

	queries := s.queries.WithTx(change)

	err := errors.Join(
		queries.MoveNewcomers(ctx, tables.MoveNewcomersParams{Target: moved.To, Source: moved.From}),
		queries.MoveRemovals(ctx, tables.MoveRemovalsParams{Target: moved.To, Source: moved.From}),
		queries.MoveSamples(ctx, tables.MoveSamplesParams{Target: moved.To, Source: moved.From}),
		queries.MoveWords(ctx, tables.MoveWordsParams{Target: moved.To, Source: moved.From}),
	)
	if err != nil {
		return fmt.Errorf("move spam records: %w", err)
	}

	return nil
}

// forget drops what is kept about a community that no longer exists.
func (s store) forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	queries := s.queries.WithTx(change)

	err := errors.Join(
		queries.ForgetNewcomers(ctx, place),
		queries.ForgetRemovals(ctx, place),
		queries.ForgetSamples(ctx, place),
		queries.ForgetWords(ctx, place),
	)
	if err != nil {
		return fmt.Errorf("forget spam records: %w", err)
	}

	return nil
}
