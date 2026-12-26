package azumi

import (
	"context"
	"strconv"

	"github.com/risinghq/botkit/module"
)

// counts is a glance at one number.
func counts(label string, count func(context.Context) (int, error)) func(context.Context, module.Visit) ([]module.Figure, error) {
	return func(ctx context.Context, _ module.Visit) ([]module.Figure, error) {
		found, err := count(ctx)
		if err != nil {
			return nil, err
		}

		return []module.Figure{{Label: label, Value: strconv.Itoa(found)}}, nil
	}
}
