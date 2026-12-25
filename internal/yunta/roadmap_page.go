package yunta

import (
	"context"
	"fmt"
	"strconv"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func (r roadmap) page() []module.Section {
	type added struct {
		Title  string `label:"What to build"`
		Detail string `label:"Detail"        optional:"true"`
	}

	remove := module.Action{
		Label: labelDelete, Confirm: "Delete this item and its votes?",
		Run: module.Submits(func(ctx context.Context, _ module.Visit, number string, _ struct{}) (string, error) {
			return saidDeleted, r.remove(ctx, number)
		}),
	}
	decline, reopen := r.moves("Decline", declined), r.moves("Reopen", open)

	return []module.Section{{
		Title: "Waiting for you", About: "What supporters suggested. Nobody can vote for it before you approve it.",
		Read:       r.showing(proposed, "No suggestions."),
		RowActions: []module.Action{r.moves("Approve", open), decline, remove},
	}, {
		Title: "Open for votes",
		About: fmt.Sprintf("Each supporter backs up to %d of these. A vote weighs as many points as they gave coffees, up to %d.",
			maxVotes, maxPoints),
		Read: r.showOpen,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, input added) (string, error) {
				return saidAdded, r.add(ctx, &wish{title: input.Title, detail: input.Detail, state: open, since: visit.Now}, 0)
			}),
		}},
		RowActions: []module.Action{r.moves("Shipped", shipped), decline, remove},
	}, {
		Title: "Finished", Read: r.showing(shipped, "Nothing yet."), RowActions: []module.Action{reopen, remove},
	}, {
		Title: "Declined", Read: r.showing(declined, "Nothing."), RowActions: []module.Action{reopen, remove},
	}}
}

// showing reads the items in state.
func (r roadmap) showing(state, empty string) func(context.Context, module.Visit) (module.Content, error) {
	return func(ctx context.Context, _ module.Visit) (module.Content, error) {
		items, err := r.query(ctx, `WHERE i.state = ?`, mostWanted, state)
		if err != nil {
			return module.Content{}, err
		}

		content := module.Content{
			Columns: []string{"Item", "Detail", "Points", "Backers", "Suggested by", columnAdded}, Empty: empty,
		}

		for _, one := range items {
			content.Rows = append(content.Rows, module.Row{
				ID: strconv.FormatInt(one.id, 10), Cells: []any{one.title, one.detail, one.points, one.backers, one.proposer, one.since},
			})
		}

		return content, nil
	}
}

// showOpen adds who can vote to the open items.
func (r roadmap) showOpen(ctx context.Context, visit module.Visit) (module.Content, error) {
	content, err := r.showing(open, "Nothing to vote on. Add the first.")(ctx, visit)
	if err != nil {
		return module.Content{}, err
	}

	all, err := r.supporters.list(ctx)
	if err != nil {
		return module.Content{}, err
	}

	voters, points := 0, 0

	for _, one := range all {
		if one.identities != "" {
			voters++
			points += min(one.coffees, maxPoints)
		}
	}

	content.Figures = []module.Figure{
		{Label: "Supporters who can vote", Value: strconv.Itoa(voters), Of: strconv.Itoa(len(all))},
		{Label: "Points they have", Value: strconv.Itoa(points)},
	}

	return content, nil
}

// moves is a button that brings an item to state.
func (r roadmap) moves(label, state string) module.Action {
	return module.Action{
		Label: label,
		Run: module.Submits(func(ctx context.Context, visit module.Visit, number string, _ struct{}) (string, error) {
			settled := int64(0)
			if state != open {
				settled = visit.Now.Unix()
			}

			isMoved, err := module.Change(ctx, r.database,
				`UPDATE yunta_roadmap SET state = ?, settled_at = ? WHERE id = ?`, state, settled, number)
			if err != nil {
				return "", fmt.Errorf("move an item of the roadmap: %w", err)
			}

			if !isMoved {
				return "", messaging.Refuse("This item is not on the roadmap any more.")
			}

			return "Done.", nil
		}),
	}
}

func (r roadmap) remove(ctx context.Context, number string) error {
	_, err := r.database.ExecContext(ctx, `DELETE FROM yunta_roadmap WHERE id = ?`, number)
	if err != nil {
		return fmt.Errorf("delete from the roadmap: %w", err)
	}

	return nil
}
