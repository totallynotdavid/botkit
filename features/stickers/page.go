package stickers

import (
	"context"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func (l library) page() []module.Section {
	return []module.Section{{
		Title:   "Kept stickers",
		About:   "Those that each community can ask for by name.",
		Read:    l.read,
		Picture: l.picture,
		RowActions: []module.Action{{
			Label: "Remove", Confirm: "Remove this sticker for good?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
				shelf, name := kept(row)

				return "Removed.", l.store.remove(ctx, shelf, name)
			}),
		}},
	}}
}

func (l library) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	all, err := l.store.all(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Name", "Community", "Kept by"},
		Empty:   "None yet. Someone replies to a picture with “stickers keep” and a name.",
	}

	for _, one := range all {
		content.Rows = append(content.Rows, module.Row{
			ID:    string(one.Community) + " " + one.Name,
			Cells: []any{one.Name, visit.Chat(ctx, one.Community), visit.Person(ctx, one.Person)},
		})
	}

	return content, nil
}

func (l library) picture(ctx context.Context, row string) (messaging.Image, error) {
	shelf, name := kept(row)

	found, err := l.find(ctx, shelf, name)
	if err != nil {
		return messaging.Image{}, err
	}

	return messaging.Image{Data: found.Data, MIME: "image/webp"}, nil
}

// kept is the sticker of a row. An address has no spaces, and a name can.
func kept(row string) (shelf messaging.Address, name string) {
	community, name, _ := strings.Cut(row, " ")

	return messaging.Address(community), name
}
