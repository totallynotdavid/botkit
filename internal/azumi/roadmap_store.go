package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
)

// noLimit is a LIMIT that leaves nothing out.
const noLimit = -1

// roadmapStore is the only one that reads and writes the items and their votes. It
// reads the table of supportersStore for what a vote weighs.
type roadmapStore struct{ tables *tables.Store }

// wish is an item of the roadmap.
type wish struct {
	id                   int64
	title, detail, state string
	// proposer is the name of the supporter, or empty.
	proposer string
	since    time.Time
	backers  int
	points   int
}

func wishFrom(row *tables.WishesByPointsRow) *wish {
	return &wish{
		id: row.ID, title: row.Title, detail: row.Detail, state: row.State, proposer: row.Proposer,
		since: time.Unix(row.CreatedAt, 0), backers: int(row.Backers), points: int(row.Points),
	}
}

// mostWanted lists the items in state, the most wanted first.
func (s roadmapStore) mostWanted(ctx context.Context, state string, most int) ([]*wish, error) {
	rows, err := s.tables.WishesByPoints(ctx, tables.WishesByPointsParams{
		Heaviest: maxPoints, State: state, Most: int64(most),
	})

	return wishes(rows, wishFrom, err)
}

// lastSettled lists the items in state, the last that came there first.
func (s roadmapStore) lastSettled(ctx context.Context, state string, most int) ([]*wish, error) {
	rows, err := s.tables.WishesBySettled(ctx, tables.WishesBySettledParams{
		Heaviest: maxPoints, State: state, Most: int64(most),
	})

	return wishes(rows, func(row *tables.WishesBySettledRow) *wish { return wishFrom((*tables.WishesByPointsRow)(row)) }, err)
}

// backedBy lists the open items that voter backs, the most wanted first.
func (s roadmapStore) backedBy(ctx context.Context, voter int64) ([]*wish, error) {
	rows, err := s.tables.WishesBackedBy(ctx, tables.WishesBackedByParams{Heaviest: maxPoints, Voter: voter})

	return wishes(rows, func(row *tables.WishesBackedByRow) *wish { return wishFrom((*tables.WishesByPointsRow)(row)) }, err)
}

// item is nil when there is none with number.
func (s roadmapStore) item(ctx context.Context, number int64) (*wish, error) {
	rows, err := s.tables.WishWith(ctx, tables.WishWithParams{Heaviest: maxPoints, ID: number})

	found, err := wishes(rows, func(row *tables.WishWithRow) *wish { return wishFrom((*tables.WishesByPointsRow)(row)) }, err)
	if err != nil || len(found) == 0 {
		return nil, err
	}

	return found[0], nil
}

// wishes makes the items of what a query returned.
func wishes[Row any](rows []Row, from func(*Row) *wish, err error) ([]*wish, error) {
	if err != nil {
		return nil, fmt.Errorf("read the roadmap: %w", err)
	}

	return each(rows, from), nil
}

// vote reports false when voter backs most other open items already. Voting for the
// same item again changes nothing.
func (s roadmapStore) vote(ctx context.Context, number, voter int64, most int) (bool, error) {
	isCounted, err := changed(s.tables.AddVote(ctx, tables.AddVoteParams{Item: number, Supporter: voter, Most: int64(most)}))
	if err != nil {
		return false, fmt.Errorf("count a vote: %w", err)
	}

	return isCounted, nil
}

// add keeps a new item. Its proposer is 0 for the operator.
func (s roadmapStore) add(ctx context.Context, item *wish, proposer int64) error {
	err := s.tables.AddWish(ctx, tables.AddWishParams{
		Title: item.title, Detail: item.detail, State: item.state,
		Proposer: sql.NullInt64{Int64: proposer, Valid: proposer != 0}, CreatedAt: item.since.Unix(),
	})
	if err != nil {
		return fmt.Errorf("add to the roadmap: %w", err)
	}

	return nil
}

// move brings an item to state, and reports whether it is still there. settled is in
// Unix seconds, or 0.
func (s roadmapStore) move(ctx context.Context, row, state string, settled int64) (bool, error) {
	isMoved, err := changed(s.tables.MoveWish(ctx, tables.MoveWishParams{State: state, SettledAt: settled, ID: rowNumber(row)}))
	if err != nil {
		return false, fmt.Errorf("move an item of the roadmap: %w", err)
	}

	return isMoved, nil
}

func (s roadmapStore) remove(ctx context.Context, row string) error {
	err := s.tables.RemoveWish(ctx, rowNumber(row))
	if err != nil {
		return fmt.Errorf("delete from the roadmap: %w", err)
	}

	return nil
}
