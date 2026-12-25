package notion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const chatsSchema = `CREATE TABLE IF NOT EXISTS notion_chats (
	chat      TEXT PRIMARY KEY,
	workspace TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS notion_links (
	code    TEXT PRIMARY KEY,
	chat    TEXT NOT NULL,
	expires INTEGER NOT NULL
)`

func createChats(ctx context.Context, database *sql.DB) error {
	_, err := database.ExecContext(ctx, chatsSchema)
	if err != nil {
		return fmt.Errorf("create the tables of Notion: %w", err)
	}

	for _, column := range []string{"access", "refresh"} {
		err = module.AddColumn(ctx, database, "notion_chats", column, "TEXT NOT NULL DEFAULT ''")
		if err != nil {
			return fmt.Errorf("extend the table of Notion: %w", err)
		}
	}

	return nil
}

// connected is the Notion of a chat. The zero value is none.
type connected struct {
	chat messaging.Address
	// workspace is a name from NOTION_TOKENS, or the one that Notion gave.
	workspace string
	// access and refresh are sealed. They are empty when the operator connected the
	// chat.
	access, refresh string
}

// isOwn reports whether somebody in the chat connected it.
func (c connected) isOwn() bool { return c.access != "" }

// author tells the operator who connected the chat.
func (c connected) author() string {
	if c.isOwn() {
		return "somebody in the chat"
	}

	return "you"
}

func (n *notion) find(ctx context.Context, chat messaging.Address) (connected, error) {
	found := connected{chat: chat}

	err := n.database.QueryRowContext(ctx, `SELECT workspace, access, refresh FROM notion_chats WHERE chat = ?`, chat).
		Scan(&found.workspace, &found.access, &found.refresh)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return connected{}, fmt.Errorf("find the Notion of a chat: %w", err)
	}

	return found, nil
}

func (n *notion) drop(ctx context.Context, chat messaging.Address) error {
	_, err := n.database.ExecContext(ctx, `DELETE FROM notion_chats WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("disconnect a chat from Notion: %w", err)
	}

	return nil
}

func forgetChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	for _, query := range []string{`DELETE FROM notion_chats WHERE chat = ?`, `DELETE FROM notion_links WHERE chat = ?`} {
		_, err := change.ExecContext(ctx, query, place)
		if err != nil {
			return fmt.Errorf("forget the Notion of a chat: %w", err)
		}
	}

	return nil
}

// cargo is the connection of a chat. It only moves, because Notion takes each
// refresh key once, and two chats would lock each other out.
func (n *notion) cargo() module.Cargo {
	return module.Cargo{Title: "Notion connection", OnlyMoves: true, List: n.loads, Carry: n.carry}
}

func (n *notion) loads(ctx context.Context, chat messaging.Address) ([]module.Load, error) {
	found, err := n.find(ctx, chat)
	if err != nil || found.workspace == "" {
		return nil, err
	}

	return []module.Load{{ID: found.workspace, Label: found.workspace, Detail: "Connected by " + found.author()}}, nil
}

func (n *notion) carry(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	if !n.renewing.TryLock() {
		return messaging.Refuse("The bot is using this connection right now. Try again in a moment.")
	}
	defer n.renewing.Unlock()

	// The caller has begun to write, so what this reads stays true until it is done.
	found, err := n.find(ctx, trip.From)
	if err != nil {
		return err
	}

	if found.workspace == "" || found.workspace != trip.Load {
		return module.ErrNoLoad
	}

	there, err := n.find(ctx, trip.To)
	if err != nil {
		return err
	}

	if there.workspace != "" {
		return messaging.Refuse("The other chat is already connected to Notion.")
	}

	moved, err := n.reseal(found, trip.To)
	if err != nil {
		return err
	}

	return module.CarryRow(ctx, change, `UPDATE notion_chats SET chat = ?, access = ?, refresh = ? WHERE chat = ?`,
		moved.chat, moved.access, moved.refresh, trip.From)
}

// reseal is the connection found as chat has it. The keys are sealed for one chat.
func (n *notion) reseal(found connected, chat messaging.Address) (connected, error) {
	if !found.isOwn() {
		found.chat = chat

		return found, nil
	}

	if n.login == nil {
		return connected{}, errUnreadable
	}

	access, err := n.login.vault.Open(accessOf(found.chat), found.access)
	if err != nil {
		return connected{}, errUnreadable
	}

	refresh, err := n.login.vault.Open(refreshOf(found.chat), found.refresh)
	if err != nil {
		return connected{}, errUnreadable
	}

	return n.login.seal(chat, grant{Access: access, Refresh: refresh, Workspace: found.workspace})
}

type connection struct {
	Chat      messaging.Address `label:"Chat"`
	Workspace string            `about:"A name from NOTION_TOKENS. Empty takes the only one." label:"Notion" optional:"true"`
}

func (n *notion) page() []module.Section {
	section := module.Section{
		Title: "Connected chats",
		About: "Everyone in a connected chat can have the bot read and change what its Notion connection reaches. " +
			"Those pages are chosen in Notion.",
		Read: n.read,
		RowActions: []module.Action{{
			Label: "Disconnect", Confirm: "Take Notion away from this chat?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				return "Disconnected.", n.drop(ctx, messaging.Address(chat))
			}),
		}},
	}

	if len(n.workspaces) > 0 {
		section.Actions = []module.Action{{Label: "Connect", Run: module.Submits(n.connect)}}
	}

	return []module.Section{section}
}

func (n *notion) connect(ctx context.Context, _ module.Visit, _ string, asked connection) (string, error) {
	names := slices.Sorted(maps.Keys(n.workspaces))

	if asked.Workspace == "" && len(names) == 1 {
		asked.Workspace = names[0]
	}

	if _, ok := n.workspaces[asked.Workspace]; !ok {
		return "", messaging.Refuse("Choose one of: %s.", strings.Join(names, ", "))
	}

	return "Connected.", n.put(ctx, connected{chat: asked.Chat, workspace: asked.Workspace})
}

// put connects a chat, in place of what it was connected to.
func (n *notion) put(ctx context.Context, one connected) error {
	_, err := n.database.ExecContext(ctx, `INSERT INTO notion_chats (chat, workspace, access, refresh) VALUES (?, ?, ?, ?)
ON CONFLICT (chat) DO UPDATE SET workspace = excluded.workspace, access = excluded.access, refresh = excluded.refresh`,
		one.chat, one.workspace, one.access, one.refresh)
	if err != nil {
		return fmt.Errorf("connect a chat to Notion: %w", err)
	}

	return nil
}

func (n *notion) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	chats, err := module.Read(ctx, n.database, func(rows *sql.Rows) (connected, error) {
		var one connected

		return one, rows.Scan(&one.chat, &one.workspace, &one.access)
	}, `SELECT chat, workspace, access FROM notion_chats ORDER BY workspace, chat`)
	if err != nil {
		return module.Content{}, fmt.Errorf("read the chats of Notion: %w", err)
	}

	content := module.Content{Columns: []string{"Chat", "Notion", "Connected by"}, Empty: "No chat reaches Notion yet."}

	for _, one := range chats {
		whose := "You"
		if one.isOwn() {
			whose = "Somebody in the chat"
		}

		content.Rows = append(content.Rows, module.Row{
			ID: string(one.chat), Cells: []any{visit.Chat(ctx, one.chat), one.workspace, whose},
		})
	}

	return content, nil
}
