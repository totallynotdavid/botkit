package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// checklistStore is the only one that reads and writes the items of the checklists.
type checklistStore struct{ tables *tables.Store }

type item struct {
	id     int64
	text   string
	doneBy string
}

func itemFrom(row *tables.Item) item { return item{id: row.ID, text: row.Text, doneBy: row.DoneBy} }

// all lists the open items first.
func (s checklistStore) all(ctx context.Context, chat messaging.Address) ([]item, error) {
	rows, err := s.tables.ItemsOf(ctx, chat)

	return each(rows, itemFrom), err
}

func (s checklistStore) open(ctx context.Context, chat messaging.Address) ([]item, error) {
	rows, err := s.tables.OpenItemsOf(ctx, chat)

	return each(rows, itemFrom), err
}

// done lists up to most items, the last one done first.
func (s checklistStore) done(ctx context.Context, chat messaging.Address, most int) ([]item, error) {
	rows, err := s.tables.DoneItemsOf(ctx, tables.DoneItemsOfParams{Chat: chat, Most: int64(most)})

	return each(rows, itemFrom), err
}

func (s checklistStore) countOpen(ctx context.Context) (int, error) {
	return whole(s.tables.CountOpenItems(ctx))
}

// The four below return the items that they changed.

func (s checklistStore) add(ctx context.Context, chat messaging.Address, texts []string) ([]item, error) {
	rows, err := s.tables.AddItems(ctx, tables.AddItemsParams{Chat: chat, Texts: list(texts)})

	return each(rows, itemFrom), err
}

func (s checklistStore) complete(
	ctx context.Context, chat messaging.Address, numbers []int64, by string, at time.Time,
) ([]item, error) {
	rows, err := s.tables.CompleteItems(ctx, tables.CompleteItemsParams{
		DoneBy: by, DoneAt: at.Unix(), Chat: chat, Numbers: list(numbers),
	})

	return each(rows, itemFrom), err
}

func (s checklistStore) reopen(ctx context.Context, chat messaging.Address, numbers []int64) ([]item, error) {
	rows, err := s.tables.ReopenItems(ctx, tables.ReopenItemsParams{Chat: chat, Numbers: list(numbers)})

	return each(rows, itemFrom), err
}

// remove drops the items with the numbers, and with isDone also all that are done.
func (s checklistStore) remove(ctx context.Context, chat messaging.Address, numbers []int64, isDone bool) ([]item, error) {
	if isDone {
		rows, err := s.tables.RemoveItemsAndDone(ctx, tables.RemoveItemsAndDoneParams{Chat: chat, Numbers: list(numbers)})

		return each(rows, itemFrom), err
	}

	rows, err := s.tables.RemoveItems(ctx, tables.RemoveItemsParams{Chat: chat, Numbers: list(numbers)})

	return each(rows, itemFrom), err
}

func carryItem(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	queries, number := tables.New(change), rowNumber(trip.Load)

	if trip.IsCopy {
		return carried(queries.CopyItem(ctx, tables.CopyItemParams{Target: trip.To, Source: trip.From, ID: number}))
	}

	return carried(queries.MoveItem(ctx, tables.MoveItemParams{Target: trip.To, Source: trip.From, ID: number}))
}

func deleteItems(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).RemoveItemsOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("delete the checklist of a chat: %w", err)
	}

	return nil
}
