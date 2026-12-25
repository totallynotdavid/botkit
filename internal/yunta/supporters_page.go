package yunta

import (
	"context"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/module"
)

// profile is what the operator can change about a supporter.
type profile struct {
	Name    string `label:"Name"`
	Who     string `about:"Their phone number or id in the chats, with commas between several. Without it they cannot vote." label:"Who they are" optional:"true"`
	Coffees int    `about:"What their vote weighs, up to 5. No chat ever sees it."                                           label:"Coffees"      optional:"true"`
	Note    string `about:"The bot reads it out with the name."                                                              label:"Note"         optional:"true"`
}

func (p profile) supporter() *supporter {
	return &supporter{
		name: strings.TrimSpace(p.Name), identities: p.Who, coffees: max(p.Coffees, 1), note: strings.TrimSpace(p.Note),
	}
}

func (s supporters) page(paid *coffee) []module.Section {
	type added struct {
		profile

		Via string `choices:"Yape,Buy Me a Coffee,Code,Other" label:"How they helped"`
	}

	list := module.Section{
		Title: "Supporters",
		About: "Who has chipped in. The bot tells anyone who asks their names, how they helped and the note.",
		Read:  s.read,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, input added) (string, error) {
				own := input.supporter()
				own.via, own.since = input.Via, visit.Now

				return saidAdded, s.create(ctx, own)
			}),
		}},
		RowActions: []module.Action{{
			Label: "Edit",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, number string, input profile) (string, error) {
				return saidSaved, s.change(ctx, number, input.supporter())
			}),
		}, {
			Label: labelRemove, Confirm: "Remove this supporter? Their votes go too.",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, number string, _ struct{}) (string, error) {
				return "Removed.", s.remove(ctx, number)
			}),
		}},
	}

	if paid.canPull {
		list.Actions = append(list.Actions, paid.pullButton())
	}

	return []module.Section{list}
}

func (s supporters) read(ctx context.Context, _ module.Visit) (module.Content, error) {
	all, err := s.list(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Name", "How they helped", "Who they are", "Coffees", "Note", columnAdded},
		Empty:   "Nobody yet. Add the first.",
	}

	for _, one := range all {
		content.Rows = append(content.Rows, module.Row{
			ID:     strconv.FormatInt(one.id, 10),
			Cells:  []any{one.name, one.via, one.identities, one.coffees, one.note, one.since},
			Values: map[string]any{"name": one.name, "who": one.identities, "coffees": one.coffees, fieldNote: one.note},
		})
	}

	return content, nil
}
