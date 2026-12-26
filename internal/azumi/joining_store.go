package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
)

// keptSayings are for each chat, and more than the most that the bot says in a day,
// because the limit of a day counts them.
const keptSayings = 20

// joiningStore is the only one that reads and writes where the bot joins in, and what
// it said there.
type joiningStore struct{ tables *tables.Store }

// joined is a group where the bot joins in.
type joined struct {
	unasked.Manners
	unasked.Seen

	chat    messaging.Address
	isOn    bool
	upto    int64
	problem string
}

func joinedFrom(row *tables.Joining) joined {
	return joined{
		Manners: unasked.Manners{
			Every: row.Every, Fewest: row.Fewest, Quiet: unasked.Quiet{QuietFrom: row.QuietFrom, QuietTo: row.QuietTo},
			Most: row.Most, Note: row.Note,
		},
		Seen: unasked.Seen{LookedAt: time.Unix(row.Looked, 0)},
		chat: row.Chat, isOn: row.IsOn, upto: row.Upto, problem: row.Problem,
	}
}

// covers reports whether the bot joins in chat.
func (s joiningStore) covers(ctx context.Context, chat messaging.Address) (bool, error) {
	joins, err := s.tables.JoinsIn(ctx, chat)
	if err != nil {
		return false, fmt.Errorf("look whether the bot joins in: %w", err)
	}

	return joins, nil
}

func (s joiningStore) all(ctx context.Context) ([]joined, error) {
	rows, err := s.tables.AllJoining(ctx)

	return each(rows, joinedFrom), err
}

// on lists the group first that the bot looked at longest ago.
func (s joiningStore) on(ctx context.Context) ([]joined, error) {
	rows, err := s.tables.JoiningOn(ctx)

	return each(rows, joinedFrom), err
}

// add refuses a group that is there already.
func (s joiningStore) add(ctx context.Context, one *joined) error {
	isNew, err := changed(s.tables.AddJoining(ctx, tables.AddJoiningParams{
		Chat: one.chat, IsOn: one.isOn, Every: one.Every, Fewest: one.Fewest, QuietFrom: one.QuietFrom, QuietTo: one.QuietTo,
		Most: one.Most, Note: one.Note, Upto: one.upto,
	}))
	if err == nil && !isNew {
		return errGroupListed()
	}

	return err
}

// change refuses a group that is gone. The upto of one only counts for a group that
// was off, and never goes back.
func (s joiningStore) change(ctx context.Context, one *joined) error {
	isThere, err := changed(s.tables.ChangeJoining(ctx, tables.ChangeJoiningParams{
		Chat: one.chat, IsOn: one.isOn, Every: one.Every, Fewest: one.Fewest, QuietFrom: one.QuietFrom, QuietTo: one.QuietTo,
		Most: one.Most, Note: one.Note, Upto: one.upto,
	}))
	if err == nil && !isThere {
		return errGroupGone()
	}

	return err
}

func errGroupListed() error {
	return messaging.Refuse("That group is in the list already. Change it there.")
}

func errGroupGone() error { return messaging.Refuse("That group is gone from the list.") }

// claim moves looked to now. It reports false when another run was faster.
func (s joiningStore) claim(ctx context.Context, one *joined, now time.Time) (bool, error) {
	return changed(s.tables.ClaimJoining(ctx, tables.ClaimJoiningParams{
		Now: now.Unix(), Chat: one.chat, Looked: one.LookedAt.Unix(),
	}))
}

// finish keeps what the bot said, if anything. People have it by now, so a stopping bot
// still writes it down.
func (s joiningStore) finish(ctx context.Context, chat messaging.Address, upto int64, said string, now time.Time) error {
	ctx = context.WithoutCancel(ctx)

	return s.tables.Together(ctx, func(change *tables.Queries) error {
		err := change.FinishJoining(ctx, tables.FinishJoiningParams{Upto: upto, Chat: chat})
		if err != nil || said == "" {
			return err
		}

		return errors.Join(
			change.AddSaying(ctx, tables.AddSayingParams{Chat: chat, Text: said, At: now.Unix()}),
			change.KeepSayings(ctx, tables.KeepSayingsParams{Chat: chat, Most: keptSayings}))
	})
}

// fail keeps why the bot could not join in, even when it is stopping.
func (s joiningStore) fail(ctx context.Context, chat messaging.Address, problem string) error {
	return s.tables.FailJoining(context.WithoutCancel(ctx), tables.FailJoiningParams{Problem: problem, Chat: chat})
}

func (s joiningStore) remove(ctx context.Context, chat messaging.Address) error {
	return s.tables.Together(ctx, func(change *tables.Queries) error { return forgetJoining(ctx, change, chat) })
}

// saying is one time that the bot joined in.
type saying struct {
	id   int64
	chat messaging.Address
	text string
	at   time.Time
}

// sayings lists the last ones of all chats, the newest first.
func (s joiningStore) sayings(ctx context.Context, most int) ([]saying, error) {
	rows, err := s.tables.LastSayings(ctx, int64(most))

	return each(rows, func(row *tables.Saying) saying {
		return saying{id: row.ID, chat: row.Chat, text: row.Text, at: time.Unix(row.At, 0)}
	}), err
}

func (s joiningStore) countSayings(ctx context.Context, chat messaging.Address, since time.Time) (int, error) {
	return whole(s.tables.CountSayings(ctx, tables.CountSayingsParams{Chat: chat, Since: since.Unix()}))
}

func deleteJoining(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	return forgetJoining(ctx, tables.New(change), chat)
}

func forgetJoining(ctx context.Context, change *tables.Queries, chat messaging.Address) error {
	err := errors.Join(change.RemoveJoining(ctx, chat), change.RemoveSayingsOf(ctx, chat))
	if err != nil {
		return fmt.Errorf("delete where the bot joins in: %w", err)
	}

	return nil
}
