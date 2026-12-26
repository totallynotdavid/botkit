package notion

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// isOwn reports whether somebody in the chat connected it.
func (c connected) isOwn() bool { return c.access != "" }

// author tells the operator who connected the chat.
func (c connected) author() string {
	if c.isOwn() {
		return "somebody in the chat"
	}

	return "you"
}

// cargo is the connection of a chat. It only moves, because Notion takes each
// refresh key once, and two chats would lock each other out.
func (n *notion) cargo() module.Cargo {
	return module.Cargo{Title: "Notion connection", OnlyMoves: true, List: n.loads, Carry: n.carry}
}

func (n *notion) loads(ctx context.Context, chat messaging.Address) ([]module.Load, error) {
	found, err := n.store.find(ctx, chat)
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

	kept := n.store.inside(change)

	found, err := kept.find(ctx, trip.From)
	if err != nil {
		return err
	}

	if found.workspace == "" || found.workspace != trip.Load {
		return module.ErrNoLoad
	}

	there, err := kept.find(ctx, trip.To)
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

	return kept.move(ctx, trip.From, moved)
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
				return "Disconnected.", n.store.drop(ctx, messaging.Address(chat))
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

	return "Connected.", n.store.put(ctx, connected{chat: asked.Chat, workspace: asked.Workspace})
}

func (n *notion) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	chats, err := n.store.all(ctx)
	if err != nil {
		return module.Content{}, err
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
