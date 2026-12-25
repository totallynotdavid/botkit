// Package notion is the module that lets an AI read and write Notion, in the
// chats that the operator connects.
package notion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	timeout = 30 * time.Second

	// version fixes the shape of what Notion answers.
	version = "2026-12-01"

	schema = `CREATE TABLE IF NOT EXISTS notion_chats (
	chat      TEXT PRIMARY KEY,
	workspace TEXT NOT NULL
)`
)

var errTokens = errors.New("NOTION_TOKENS needs a name for each token, such as work=TOKEN,home=TOKEN")

type notion struct {
	database *sql.DB
	// workspaces are the connections to Notion, by the names that the operator chose.
	workspaces map[string]api
}

// New is a module.New. NOTION_TOKENS has the tokens of the connections to
// Notion. Without any, the module has nothing to offer.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	tokens, err := readTokens(host.Env.String("NOTION_TOKENS", ""))
	if err != nil {
		return module.Module{}, err
	}

	if len(tokens) == 0 {
		host.Log.InfoContext(ctx, "notion disabled: NOTION_TOKENS is empty")

		return module.Module{}, nil
	}

	_, err = host.Database.ExecContext(ctx, schema)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the table of Notion: %w", err)
	}

	feature := &notion{database: host.Database, workspaces: map[string]api{}}

	for name, token := range tokens {
		feature.workspaces[name] = api{rest.Client{
			HTTP:   &http.Client{Timeout: timeout},
			URL:    host.Env.String("NOTION_API_URL", "https://api.notion.com/v1"),
			Header: http.Header{"Authorization": {"Bearer " + token}, "Notion-Version": {version}},
		}}
	}

	return module.Module{
		Name:     "notion",
		About:    "Reads and writes Notion, in the chats that you connect.",
		Tools:    feature.tools(),
		Page:     feature.page(),
		OnDelete: forgetChat,
	}, nil
}

// readTokens reads "work=TOKEN,home=TOKEN". A token on its own is called notion.
func readTokens(setting string) (map[string]string, error) {
	tokens := map[string]string{}

	if setting == "" {
		return tokens, nil
	}

	if !strings.ContainsAny(setting, "=,") {
		return map[string]string{"notion": strings.TrimSpace(setting)}, nil
	}

	for pair := range strings.SplitSeq(setting, ",") {
		name, token, _ := strings.Cut(pair, "=")
		name, token = strings.TrimSpace(name), strings.TrimSpace(token)

		if name == "" || token == "" {
			return nil, errTokens
		}

		tokens[name] = token
	}

	return tokens, nil
}

// workspaceOf is the connection that the operator gave the chat of msg.
func (n *notion) workspaceOf(ctx context.Context, msg messaging.Message) (api, error) {
	var name string

	err := n.database.QueryRowContext(ctx, `SELECT workspace FROM notion_chats WHERE chat = ?`, msg.Chat).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return api{}, fmt.Errorf("find the Notion of a chat: %w", err)
	}

	workspace, ok := n.workspaces[name]
	if !ok {
		return api{}, messaging.Refuse("This chat is not connected to Notion. Whoever runs the bot can connect it on the bot's website.")
	}

	return workspace, nil
}

type connection struct {
	Chat      messaging.Address `label:"Chat"`
	Workspace string            `about:"A name from NOTION_TOKENS. Empty takes the only one." label:"Notion" optional:"true"`
}

func (n *notion) page() []module.Section {
	return []module.Section{{
		Title: "Connected chats",
		About: "Everyone in a connected chat can have the bot read and change what its Notion connection reaches. " +
			"You choose those pages in Notion.",
		Read:    n.read,
		Actions: []module.Action{{Label: "Connect", Run: module.Submits(n.connect)}},
		RowActions: []module.Action{{
			Label: "Disconnect", Confirm: "Take Notion away from this chat?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				_, err := n.database.ExecContext(ctx, `DELETE FROM notion_chats WHERE chat = ?`, chat)
				if err != nil {
					return "", fmt.Errorf("disconnect a chat from Notion: %w", err)
				}

				return "Disconnected.", nil
			}),
		}},
	}}
}

func (n *notion) connect(ctx context.Context, _ module.Visit, _ string, asked connection) (string, error) {
	names := slices.Sorted(maps.Keys(n.workspaces))

	if asked.Workspace == "" && len(names) == 1 {
		asked.Workspace = names[0]
	}

	if _, ok := n.workspaces[asked.Workspace]; !ok {
		return "", messaging.Refuse("Choose one of: %s.", strings.Join(names, ", "))
	}

	_, err := n.database.ExecContext(ctx, `INSERT INTO notion_chats (chat, workspace) VALUES (?, ?)
ON CONFLICT (chat) DO UPDATE SET workspace = excluded.workspace`, asked.Chat, asked.Workspace)
	if err != nil {
		return "", fmt.Errorf("connect a chat to Notion: %w", err)
	}

	return "Connected.", nil
}

func (n *notion) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	rows, err := n.database.QueryContext(ctx, `SELECT chat, workspace FROM notion_chats ORDER BY workspace, chat`)
	if err != nil {
		return module.Content{}, fmt.Errorf("read the chats of Notion: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	content := module.Content{Columns: []string{"Chat", "Notion"}, Empty: "No chat reaches Notion yet. Connect the first."}

	for rows.Next() {
		var (
			chat      messaging.Address
			workspace string
		)

		err := rows.Scan(&chat, &workspace)
		if err != nil {
			return module.Content{}, fmt.Errorf("read a chat of Notion: %w", err)
		}

		content.Rows = append(content.Rows, module.Row{ID: string(chat), Cells: []any{visit.Chat(ctx, chat), workspace}})
	}

	err = rows.Err()
	if err != nil {
		return module.Content{}, fmt.Errorf("read the chats of Notion: %w", err)
	}

	return content, nil
}

func forgetChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM notion_chats WHERE chat = ?`, place)
	if err != nil {
		return fmt.Errorf("forget the Notion of a chat: %w", err)
	}

	return nil
}
