package sheets

import (
	"context"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

type connecting struct {
	Chat messaging.Address `label:"Chat"`
	Name string            `about:"What the chat calls it, such as Budget"           label:"Name"`
	Link string            `about:"The address of the sheet, as your browser has it" label:"Link"`
}

func (s *sheets) page() []module.Section {
	if s.private == nil {
		return nil
	}

	return []module.Section{{
		Title: "Connected sheets",
		About: "Everyone in the chat can have the bot read and change these. In Google Sheets, first share the sheet with " +
			s.private.email + " as an editor.",
		Read:    s.list,
		Actions: []module.Action{{Label: "Connect", Run: module.Submits(s.connect)}},
		RowActions: []module.Action{{
			Label: "Disconnect", Confirm: "Take this sheet away from the chat? The sheet itself stays.",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
				chat, name, _ := strings.Cut(row, " ")

				return "Disconnected.", s.store.disconnect(ctx, messaging.Address(chat), name)
			}),
		}},
	}}
}

func (s *sheets) connect(ctx context.Context, _ module.Visit, _ string, asked connecting) (string, error) {
	where, ok := refIn(asked.Link)
	if !ok {
		return "", messaging.Refuse("That is not a link to a Google sheet.")
	}

	// A sheet that nobody shared with the bot fails here, and not in the chat.
	found, err := s.private.describe(ctx, where.id)
	if err != nil {
		return "", err
	}

	err = s.store.connect(ctx, asked.Chat, strings.TrimSpace(asked.Name), where.id)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("Connected “%s”.", found.Properties.Title), nil
}

func (s *sheets) list(ctx context.Context, visit module.Visit) (module.Content, error) {
	all, err := s.store.all(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{Columns: []string{"Name", "Chat", "Sheet"}, Empty: "No chat has a sheet yet. Connect the first."}

	for _, one := range all {
		content.Rows = append(content.Rows, module.Row{
			// An address has no spaces, and a name can.
			ID: string(one.Chat) + " " + one.Name, Cells: []any{one.Name, visit.Chat(ctx, one.Chat), one.Sheet},
		})
	}

	return content, nil
}
