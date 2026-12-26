package azumi

import (
	"context"
	"fmt"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/azumi/internal/tables"
)

// usageStore is the only one that reads and writes what the models took.
type usageStore struct{ tables *tables.Store }

// spent is what one call took. Only that of Claude has tokens and a cost.
type spent struct {
	ai.Usage

	kind, model string
	characters  int64
}

// total adds up some calls.
type total struct {
	spent

	calls int64
	last  time.Time
}

func (s usageStore) add(ctx context.Context, took *spent, at time.Time) error {
	err := s.tables.AddUsage(ctx, tables.AddUsageParams{
		Kind: took.kind, Model: took.model, Input: took.Input, Cached: took.Cached, Output: took.Output,
		Searches: took.Searches, Micros: took.Cost, Characters: took.characters, At: at.Unix(),
	})
	if err != nil {
		return fmt.Errorf("save what a call used: %w", err)
	}

	return nil
}

// between adds up the calls from since until the end of the second until, of any kind
// and model.
func (s usageStore) between(ctx context.Context, since, until time.Time) (total, error) {
	sum, err := s.tables.UsageBetween(ctx, tables.UsageBetweenParams{Since: since.Unix(), Until: until.Unix()})
	if err != nil {
		return total{}, fmt.Errorf("add up what the calls used: %w", err)
	}

	return total{
		spent: spent{
			Usage: ai.Usage{
				Input: sum.Input, Cached: sum.Cached, Output: sum.Output, Cost: ai.Dollars(sum.Micros),
			},
			characters: sum.Characters,
		},
		calls: sum.Calls, last: time.Unix(sum.Last, 0),
	}, nil
}

// byModel adds up the calls of each model for each kind, the dearest first.
func (s usageStore) byModel(ctx context.Context) ([]total, error) {
	rows, err := s.tables.UsageByModel(ctx)

	return each(rows, func(sum *tables.UsageByModelRow) total {
		return total{
			spent: spent{
				Usage: ai.Usage{
					Input: sum.Input, Cached: sum.Cached, Output: sum.Output, Cost: ai.Dollars(sum.Micros),
				},
				kind: sum.Kind, model: sum.Model, characters: sum.Characters,
			},
			calls: sum.Calls, last: time.Unix(sum.Last, 0),
		}
	}), err
}
