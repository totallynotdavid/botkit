package spam

import (
	"context"
	"strconv"

	"github.com/risinghq/botkit/module"
)

const shownRemovals = 50

func (f *filter) page() []module.Section {
	return []module.Section{{
		Title: "Removed",
		About: "The latest messages removed as spam.",
		Read:  f.read,
		RowActions: []module.Action{{
			Label: "Not spam", Confirm: "Let members send this text again?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
				return "Allowed.", f.store.allow(ctx, row)
			}),
		}},
	}}
}

func (f *filter) read(ctx context.Context, _ module.Visit) (module.Content, error) {
	removed, err := f.store.latest(ctx, shownRemovals)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{Columns: []string{"When", "Member", "Why", "Message"}, Empty: "No spam yet."}

	for _, entry := range removed {
		content.Rows = append(content.Rows, module.Row{
			ID: strconv.FormatInt(entry.id, 10), Cells: []any{entry.at, entry.name, entry.reason, entry.text},
		})
	}

	return content, nil
}
