package azumi

import (
	"context"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/module"
)

// profile is what the operator can change about a supporter.
type profile struct {
	Name   string `label:"Name"`
	Who    string `about:"Their phone number or id in the chats, with commas between several. Without it they cannot vote." label:"Who they are" optional:"true"`
	Weight int    `about:"How many points their vote is worth, up to 5. No chat ever sees it."                              label:"Vote weight"  optional:"true"`
	Note   string `about:"The bot reads it out with the name."                                                              label:"Note"         optional:"true"`
}

func (p profile) supporter() *supporter {
	return &supporter{
		name: strings.TrimSpace(p.Name), identities: p.Who, weight: max(p.Weight, 1), note: strings.TrimSpace(p.Note),
	}
}

func (s supporters) page() []module.Section {
	type added struct {
		profile

		Via string `choices:"Yape,Code,Other" label:"How they helped"`
	}

	return []module.Section{{
		Title: "Supporters",
		About: "Who has chipped in. The bot tells anyone who asks their names, how they helped and the note.",
		Read:  s.read,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, input added) (string, error) {
				own := input.supporter()
				own.via, own.since = input.Via, visit.Now

				return saidAdded, s.store.create(ctx, own)
			}),
		}},
		RowActions: []module.Action{{
			Label: "Edit",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, number string, input profile) (string, error) {
				return saidSaved, s.store.change(ctx, number, input.supporter())
			}),
		}, {
			Label: labelRemove, Confirm: "Remove this supporter? Their votes go too.",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, number string, _ struct{}) (string, error) {
				return "Removed.", s.store.remove(ctx, number)
			}),
		}},
	}}
}

func (s supporters) read(ctx context.Context, _ module.Visit) (module.Content, error) {
	all, err := s.store.all(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Name", "How they helped", "Who they are", "Vote weight", "Note", columnAdded},
		Empty:   "Nobody yet. Add the first.",
	}

	for _, one := range all {
		content.Rows = append(content.Rows, module.Row{
			ID:     strconv.FormatInt(one.id, 10),
			Cells:  []any{one.name, one.via, one.identities, one.weight, one.note, one.since},
			Values: map[string]any{"name": one.name, "who": one.identities, "weight": one.weight, fieldNote: one.note},
		})
	}

	return content, nil
}
