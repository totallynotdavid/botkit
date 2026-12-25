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
		Read:    s.shelf.read,
		Actions: []module.Action{{Label: "Connect", Run: module.Submits(s.connect)}},
		RowActions: []module.Action{{
			Label: "Disconnect", Confirm: "Take this sheet away from the chat? The sheet itself stays.",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
				chat, name, _ := strings.Cut(row, " ")

				_, err := s.shelf.database.ExecContext(ctx, `DELETE FROM sheets_connected WHERE chat = ? AND name = ?`, chat, name)
				if err != nil {
					return "", fmt.Errorf("disconnect a sheet: %w", err)
				}

				return "Disconnected.", nil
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

	_, err = s.shelf.database.ExecContext(ctx, `INSERT INTO sheets_connected (chat, name, sheet) VALUES (?, ?, ?)
ON CONFLICT (chat, name) DO UPDATE SET sheet = excluded.sheet`, asked.Chat, strings.TrimSpace(asked.Name), where.id)
	if err != nil {
		return "", fmt.Errorf("connect a sheet: %w", err)
	}

	return fmt.Sprintf("Connected “%s”.", found.Properties.Title), nil
}

func (s shelf) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT chat, name, sheet FROM sheets_connected ORDER BY chat, name`)
	if err != nil {
		return module.Content{}, fmt.Errorf("read the sheets: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	content := module.Content{Columns: []string{"Name", "Chat", "Sheet"}, Empty: "No chat has a sheet yet. Connect the first."}

	for rows.Next() {
		var (
			chat        messaging.Address
			name, sheet string
		)

		err := rows.Scan(&chat, &name, &sheet)
		if err != nil {
			return module.Content{}, fmt.Errorf("read a sheet: %w", err)
		}

		content.Rows = append(content.Rows, module.Row{
			ID: string(chat) + " " + name, Cells: []any{name, visit.Chat(ctx, chat), sheet},
		})
	}

	err = rows.Err()
	if err != nil {
		return module.Content{}, fmt.Errorf("read the sheets: %w", err)
	}

	return content, nil
}
