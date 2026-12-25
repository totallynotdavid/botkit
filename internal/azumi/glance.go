package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/risinghq/botkit/module"
)

// counts is a glance at how many rows there are in from, a table of the bot with or
// without a condition.
func counts(database *sql.DB, label, from string) func(context.Context, module.Visit) ([]module.Figure, error) {
	return func(ctx context.Context, _ module.Visit) ([]module.Figure, error) {
		var count int64

		err := database.QueryRowContext(ctx, `SELECT count(*) FROM `+from).Scan(&count)
		if err != nil {
			return nil, fmt.Errorf("count what is in %s: %w", from, err)
		}

		return []module.Figure{{Label: label, Value: strconv.FormatInt(count, 10)}}, nil
	}
}
