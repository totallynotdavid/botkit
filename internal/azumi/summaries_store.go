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

// summariesStore is the only one that reads and writes the planned summaries.
type summariesStore struct{ tables *tables.Store }

type summary struct {
	id                  int64
	source, target      messaging.Address
	pattern             string
	isOn                bool
	upto                int64
	since, looked, sent time.Time
	problem             string
}

func summaryFrom(row *tables.Summary) summary {
	return summary{
		id: row.ID, source: row.Source, target: row.Target, pattern: row.Pattern, isOn: row.IsOn, upto: row.Upto,
		since: time.Unix(row.Since, 0), looked: time.Unix(row.Looked, 0), sent: time.Unix(row.Sent, 0), problem: row.Problem,
	}
}

// covers reports whether a summary of chat is on.
func (s summariesStore) covers(ctx context.Context, chat messaging.Address) (bool, error) {
	isSource, err := s.tables.IsSummarized(ctx, chat)
	if err != nil {
		return false, fmt.Errorf("look for summaries of a chat: %w", err)
	}

	return isSource, nil
}

func (s summariesStore) all(ctx context.Context) ([]summary, error) {
	rows, err := s.tables.AllSummaries(ctx)

	return each(rows, summaryFrom), err
}

func (s summariesStore) on(ctx context.Context) ([]summary, error) {
	rows, err := s.tables.SummariesOn(ctx)

	return each(rows, summaryFrom), err
}

// find refuses for a summary that is gone.
func (s summariesStore) find(ctx context.Context, row string) (*summary, error) {
	found, err := s.tables.SummaryWith(ctx, rowNumber(row))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messaging.Refuse("That summary is gone.")
	}

	if err != nil {
		return nil, fmt.Errorf("read a summary: %w", err)
	}

	one := summaryFrom(&found)

	return &one, nil
}

// save adds a summary without an id, and writes over the one that has it.
func (s summariesStore) save(ctx context.Context, one *summary) error {
	added := tables.AddSummaryParams{
		Source: one.source, Target: one.target, Pattern: one.pattern, IsOn: one.isOn, Upto: one.upto,
		Since: one.since.Unix(), Looked: one.looked.Unix(),
	}

	var err error

	if one.id == 0 {
		err = s.tables.AddSummary(ctx, added)
	} else {
		err = s.tables.ChangeSummary(ctx, tables.ChangeSummaryParams{
			Source: added.Source, Target: added.Target, Pattern: added.Pattern, IsOn: added.IsOn, Upto: added.Upto,
			Since: added.Since, Looked: added.Looked, ID: one.id,
		})
	}

	if err != nil {
		return fmt.Errorf("save a summary: %w", err)
	}

	return nil
}

func (s summariesStore) remove(ctx context.Context, row string) error {
	return s.tables.RemoveSummary(ctx, rowNumber(row))
}

// claim moves looked to now. It reports false when another run was faster.
func (s summariesStore) claim(ctx context.Context, one *summary, now time.Time) (bool, error) {
	return changed(s.tables.ClaimSummary(ctx, tables.ClaimSummaryParams{
		Now: now.Unix(), ID: one.id, Looked: one.looked.Unix(),
	}))
}

// fail keeps why a summary was not sent, even when the bot is stopping.
func (s summariesStore) fail(ctx context.Context, id int64, problem string) error {
	err := s.tables.FailSummary(context.WithoutCancel(ctx), tables.FailSummaryParams{Problem: problem, ID: id})
	if err != nil {
		return fmt.Errorf("keep why a summary failed: %w", err)
	}

	return nil
}

// finish keeps what a summary covered. People have it by now, so a stopping bot
// still writes it down.
func (s summariesStore) finish(ctx context.Context, id, upto int64, now time.Time) error {
	err := s.tables.FinishSummary(context.WithoutCancel(ctx), tables.FinishSummaryParams{Upto: upto, Now: now.Unix(), ID: id})
	if err != nil {
		return fmt.Errorf("keep what a summary covered: %w", err)
	}

	return nil
}

func deleteSummaries(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).RemoveSummariesOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("delete the summaries of a chat: %w", err)
	}

	return nil
}
