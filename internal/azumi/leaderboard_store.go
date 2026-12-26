package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/internal/board"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
)

// leaderboardStore is the only one that reads and writes who hears of the board, and
// what they heard.
type leaderboardStore struct{ tables *tables.Store }

// watch is a group that hears how the project stands.
type watch struct {
	unasked.Quiet

	chat               messaging.Address
	isOn               bool
	pattern            string
	most               int
	onlyNews, picture  bool
	language, note     string
	ends, looked, sent time.Time
	last               board.Mark
	day                string
	told               int
	cheers             []string
	problem            string
}

func watchFrom(row *tables.Watch) watch {
	one := watch{
		Quiet: unasked.Quiet{QuietFrom: row.QuietFrom, QuietTo: row.QuietTo},
		chat:  row.Chat, isOn: row.IsOn, pattern: row.Pattern, most: row.Most, onlyNews: row.OnlyNews, picture: row.Picture,
		language: row.Language, note: row.Note,
		ends: time.Unix(row.Ends, 0), looked: time.Unix(row.Looked, 0), sent: time.Unix(row.Sent, 0),
		last: board.Mark{Position: row.Position, Votes: row.Votes, Gap: row.Gap},
		day:  row.Day, told: row.Told, problem: row.Problem,
	}

	if row.Cheers != "" {
		one.cheers = strings.Split(row.Cheers, "\n")
	}

	return one
}

func (s leaderboardStore) all(ctx context.Context) ([]watch, error) {
	rows, err := s.tables.AllWatches(ctx)

	return each(rows, watchFrom), err
}

func (s leaderboardStore) on(ctx context.Context) ([]watch, error) {
	rows, err := s.tables.WatchesOn(ctx)

	return each(rows, watchFrom), err
}

// of refuses a group that is gone.
func (s leaderboardStore) of(ctx context.Context, chat messaging.Address) (*watch, error) {
	row, err := s.tables.WatchOf(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errGroupGone()
	}

	if err != nil {
		return nil, fmt.Errorf("read who hears of the leaderboard: %w", err)
	}

	one := watchFrom(&row)

	return &one, nil
}

// add refuses a group that is there already.
func (s leaderboardStore) add(ctx context.Context, one *watch) error {
	isNew, err := changed(s.tables.AddWatch(ctx, tables.AddWatchParams{
		Chat: one.chat, IsOn: one.isOn, Pattern: one.pattern, QuietFrom: one.QuietFrom, QuietTo: one.QuietTo, Most: one.most,
		OnlyNews: one.onlyNews, Picture: one.picture, Language: one.language, Note: one.note,
		Ends: one.ends.Unix(), Looked: one.looked.Unix(),
	}))
	if err == nil && !isNew {
		return errGroupListed()
	}

	return err
}

// change keeps what the group last heard, so that saving does not repeat it. It refuses
// a group that is gone.
func (s leaderboardStore) change(ctx context.Context, one *watch) error {
	isThere, err := changed(s.tables.ChangeWatch(ctx, tables.ChangeWatchParams{
		Chat: one.chat, IsOn: one.isOn, Pattern: one.pattern, QuietFrom: one.QuietFrom, QuietTo: one.QuietTo, Most: one.most,
		OnlyNews: one.onlyNews, Picture: one.picture, Language: one.language, Note: one.note,
		Ends: one.ends.Unix(), Looked: one.looked.Unix(),
	}))
	if err == nil && !isThere {
		return errGroupGone()
	}

	return err
}

// claim moves looked to now. It reports false when another run was faster.
func (s leaderboardStore) claim(ctx context.Context, one *watch, now time.Time) (bool, error) {
	return changed(s.tables.ClaimWatch(ctx, tables.ClaimWatchParams{
		Now: now.Unix(), Chat: one.chat, Looked: one.looked.Unix(),
	}))
}

// finish keeps what the group heard. It has it by now, so a stopping bot still writes
// it down.
func (s leaderboardStore) finish(ctx context.Context, one *watch) error {
	return s.tables.FinishWatch(context.WithoutCancel(ctx), tables.FinishWatchParams{
		Position: one.last.Position, Votes: one.last.Votes, Gap: one.last.Gap, Day: one.day, Told: one.told,
		Sent: one.sent.Unix(), Cheers: strings.Join(one.cheers, "\n"), Chat: one.chat,
	})
}

// keepProblem keeps why the bot could not tell a group, or "" when it could, even when
// it is stopping.
func (s leaderboardStore) keepProblem(ctx context.Context, chat messaging.Address, problem string) error {
	return s.tables.FailWatch(context.WithoutCancel(ctx), tables.FailWatchParams{Problem: problem, Chat: chat})
}

func (s leaderboardStore) remove(ctx context.Context, chat messaging.Address) error {
	return s.tables.RemoveWatch(ctx, chat)
}

func deleteWatch(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).RemoveWatch(ctx, chat)
	if err != nil {
		return fmt.Errorf("delete who hears of the leaderboard: %w", err)
	}

	return nil
}
