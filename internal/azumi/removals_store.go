package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

// removalsStore is the only one that reads and writes the rules of each group, and the
// log of what the bot did.
type removalsStore struct{ tables *tables.Store }

// ruled is a group with its rules.
type ruled struct {
	removalRules

	chat messaging.Address
}

func ruledFrom(row *tables.Rules) ruled {
	return ruled{chat: row.Chat, removalRules: removalRules{
		On: row.IsOn, OnRequest: row.OnRequest, OnOwn: row.OnOwn, WarnFirst: row.WarnsFirst, WarnHours: row.WarnHours,
		Most: row.Most, Note: row.Note,
	}}
}

func (s removalsStore) all(ctx context.Context) ([]ruled, error) {
	rows, err := s.tables.AllRules(ctx)

	return each(rows, ruledFrom), err
}

// rulesOf returns the rules of chat, which are off where the operator set none.
func (s removalsStore) rulesOf(ctx context.Context, chat messaging.Address) (removalRules, error) {
	row, err := s.tables.RulesOf(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		return removalRules{}, nil
	}

	return ruledFrom(&row).removalRules, err
}

// add refuses a group that is there already.
func (s removalsStore) add(ctx context.Context, chat messaging.Address, rules *removalRules) error {
	isNew, err := changed(s.tables.AddRules(ctx, tables.AddRulesParams{
		Chat: chat, IsOn: rules.On, OnRequest: rules.OnRequest, OnOwn: rules.OnOwn, WarnsFirst: rules.WarnFirst,
		WarnHours: rules.WarnHours, Most: rules.Most, Note: rules.Note,
	}))
	if err == nil && !isNew {
		return errGroupListed()
	}

	return err
}

// change refuses a group that is gone.
func (s removalsStore) change(ctx context.Context, chat messaging.Address, rules *removalRules) error {
	isThere, err := changed(s.tables.ChangeRules(ctx, tables.ChangeRulesParams{
		Chat: chat, IsOn: rules.On, OnRequest: rules.OnRequest, OnOwn: rules.OnOwn, WarnsFirst: rules.WarnFirst,
		WarnHours: rules.WarnHours, Most: rules.Most, Note: rules.Note,
	}))
	if err == nil && !isThere {
		return errGroupGone()
	}

	return err
}

// remove leaves the log as it is.
func (s removalsStore) remove(ctx context.Context, chat messaging.Address) error {
	return s.tables.RemoveRules(ctx, chat)
}

// decided is a line of the log.
type decided struct {
	id                          int64
	chat, person                messaging.Address
	name, askedBy, outcome, why string
	at                          time.Time
}

// record keeps what was done even when the bot is stopping, because it is done.
func (s removalsStore) record(ctx context.Context, one *decided) error {
	return s.tables.LogRemoval(context.WithoutCancel(ctx), tables.LogRemovalParams{
		Chat: one.chat, Person: one.person, Name: one.name, AskedBy: one.askedBy, Outcome: one.outcome, Why: one.why,
		At: one.at.Unix(),
	})
}

// log lists the last lines of all groups, the newest first.
func (s removalsStore) log(ctx context.Context, most int) ([]decided, error) {
	rows, err := s.tables.LastRemovals(ctx, int64(most))

	return each(rows, func(row *tables.Removal) decided {
		return decided{
			id: row.ID, chat: row.Chat, person: row.Person, name: row.Name, askedBy: row.AskedBy, outcome: row.Outcome,
			why: row.Why, at: time.Unix(row.At, 0),
		}
	}), err
}

// count is how often outcome happened in chat after since, to person or, when that is
// "", to anyone.
func (s removalsStore) count(
	ctx context.Context, chat, person messaging.Address, outcome string, since time.Time,
) (int, error) {
	return whole(s.tables.CountRemovals(ctx, tables.CountRemovalsParams{
		Chat: chat, Outcome: outcome, Since: since.Unix(), Person: person,
	}))
}

func deleteRemovals(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	queries := tables.New(change)

	err := errors.Join(queries.RemoveRules(ctx, chat), queries.RemoveRemovalsOf(ctx, chat))
	if err != nil {
		return fmt.Errorf("delete the removals: %w", err)
	}

	return nil
}
