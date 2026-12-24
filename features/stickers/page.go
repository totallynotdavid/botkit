package stickers

import (
	"context"
	"fmt"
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

				return "Removed.", l.drop(ctx, shelf, name)
			}),
		}},
	}}
}

func (l library) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	rows, err := l.database.QueryContext(ctx, `SELECT community, name, person FROM stickers ORDER BY community, name`)
	if err != nil {
		return module.Content{}, fmt.Errorf("read the stickers: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	content := module.Content{
		Columns: []string{"Name", "Community", "Kept by"},
		Empty:   "None yet. Someone replies to a picture with “stickers keep” and a name.",
	}

	for rows.Next() {
		var (
			shelf, person messaging.Address
			name          string
		)

		err := rows.Scan(&shelf, &name, &person)
		if err != nil {
			return module.Content{}, fmt.Errorf("read a sticker: %w", err)
		}

		content.Rows = append(content.Rows, module.Row{
			ID: string(shelf) + " " + name, Cells: []any{name, visit.Chat(ctx, shelf), visit.Person(ctx, person)},
		})
	}

	err = rows.Err()
	if err != nil {
		return module.Content{}, fmt.Errorf("read the stickers: %w", err)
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
