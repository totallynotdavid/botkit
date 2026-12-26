package moderation

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/moderation/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

type warning struct {
	moderator messaging.Address
	reason    string
	at        time.Time
}

type auditEntry struct {
	community messaging.Address
	action    string
	outcome   string
	member    messaging.Address
	moderator messaging.Address
	reason    string
	at        time.Time
}

// store keeps the warnings and moderation audit log of each community.
type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create moderation tables: %w", err)
	}

	return &store{queries: tables.New(database)}, nil
}

func (s *store) warn(ctx context.Context, community, member messaging.Address, given warning) error {
	err := s.queries.AddWarning(ctx, tables.AddWarningParams{
		Community: community, Member: member, Moderator: given.moderator, Reason: given.reason,
		CreatedAt: given.at.Unix(),
	})
	if err != nil {
		return fmt.Errorf("save warning of %s: %w", member, err)
	}

	return nil
}

// unwarn removes the member's latest warning and reports whether there was one.
func (s *store) unwarn(ctx context.Context, community, member messaging.Address) (bool, error) {
	removed, err := s.queries.RemoveLatestWarning(ctx, tables.RemoveLatestWarningParams{
		Community: community, Member: member,
	})
	if err != nil {
		return false, fmt.Errorf("remove warning of %s: %w", member, err)
	}

	return removed > 0, nil
}

// warnings returns the member's warnings, oldest first.
func (s *store) warnings(ctx context.Context, community, member messaging.Address) ([]warning, error) {
	rows, err := s.queries.WarningsOf(ctx, tables.WarningsOfParams{Community: community, Member: member})
	if err != nil {
		return nil, fmt.Errorf("list warnings of %s: %w", member, err)
	}

	given := make([]warning, 0, len(rows))
	for _, row := range rows {
		given = append(given, warning{moderator: row.Moderator, reason: row.Reason, at: time.Unix(row.CreatedAt, 0)})
	}

	return given, nil
}

func (s *store) audit(ctx context.Context, entry auditEntry) error {
	err := s.queries.AddEntry(ctx, tables.AddEntryParams{
		Community: entry.community, Action: entry.action, Outcome: entry.outcome,
		Member: entry.member, Moderator: entry.moderator, Reason: entry.reason, CreatedAt: entry.at.Unix(),
	})
	if err != nil {
		return fmt.Errorf("write moderation audit log: %w", err)
	}

	return nil
}

func (s *store) hasWarningSince(
	ctx context.Context, community, member messaging.Address, since time.Time,
) (bool, error) {
	count, err := s.queries.CountWarningsSince(ctx, tables.CountWarningsSinceParams{
		Community: community, Member: member, Since: since.Unix(),
	})
	if err != nil {
		return false, fmt.Errorf("check recent warning for %s: %w", member, err)
	}

	return count > 0, nil
}

func (s *store) kicksSince(ctx context.Context, community messaging.Address, since time.Time) (int, error) {
	count, err := s.queries.CountEntriesSince(ctx, tables.CountEntriesSinceParams{
		Community: community, Action: actionKick, Outcome: outcomeOK, Since: since.Unix(),
	})
	if err != nil {
		return 0, fmt.Errorf("count recent kicks: %w", err)
	}

	return int(count), nil
}

// follow takes the warnings and audit log along. A chat that leaves a community
// takes a copy, because both have the members.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	queries := tables.New(change)

	err := errors.Join(
		queries.CopyWarnings(ctx, tables.CopyWarningsParams{Target: string(move.To), Source: move.From}),
		queries.CopyLog(ctx, tables.CopyLogParams{Target: string(move.To), Source: move.From}))
	if err != nil {
		return fmt.Errorf("copy moderation state: %w", err)
	}

	if move.From != move.Chat {
		return nil
	}

	err = errors.Join(queries.RemoveWarningsOf(ctx, move.From), queries.RemoveLogOf(ctx, move.From))
	if err != nil {
		return fmt.Errorf("remove moved moderation state: %w", err)
	}

	return nil
}
