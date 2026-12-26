package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/module"
)

// A row is one call of a model, of the kind that says what for. micros has no price
// for the characters that were spoken. Times are Unix seconds.
const usageSchema = `
CREATE TABLE IF NOT EXISTS azumi_usage (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL,
    model TEXT NOT NULL,
    input INTEGER NOT NULL,
    cached INTEGER NOT NULL,
    output INTEGER NOT NULL,
    searches INTEGER NOT NULL,
    micros INTEGER NOT NULL,
    characters INTEGER NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_usage_at ON azumi_usage (at);
`

// usageStore is the only one that reads and writes what the models took.
type usageStore struct{ database *sql.DB }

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
	_, err := s.database.ExecContext(ctx, `
INSERT INTO azumi_usage (kind, model, input, cached, output, searches, micros, characters, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		took.kind, took.model, took.Input, took.Cached, took.Output, took.Searches, took.Cost,
		took.characters, at.Unix())
	if err != nil {
		return fmt.Errorf("save what a call used: %w", err)
	}

	return nil
}

// between adds up the calls from since until the end of the second until.
func (s usageStore) between(ctx context.Context, since, until time.Time) (total, error) {
	sums, err := s.query(ctx, `WHERE at BETWEEN ? AND ?`, since.Unix(), until.Unix())
	if err != nil {
		return total{}, err
	}

	return sums[0], nil
}

// byModel adds up the calls of each model for each kind, the dearest first.
func (s usageStore) byModel(ctx context.Context) ([]total, error) {
	return s.query(ctx, `GROUP BY kind, model ORDER BY sum(micros) DESC, kind, model`)
}

func (s usageStore) query(ctx context.Context, which string, args ...any) ([]total, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (total, error) {
		var (
			sum  total
			last int64
		)

		err := rows.Scan(&sum.kind, &sum.model, &sum.calls, &sum.Input, &sum.Cached, &sum.Output, &sum.Cost,
			&sum.characters, &last)
		sum.last = time.Unix(last, 0)

		return sum, err
	}, `
SELECT coalesce(max(kind), ''), coalesce(max(model), ''), count(*), coalesce(sum(input), 0), coalesce(sum(cached), 0),
       coalesce(sum(output), 0), coalesce(sum(micros), 0),
       coalesce(sum(characters), 0), coalesce(max(at), 0)
FROM azumi_usage `+which, args...)
}
