// Package notion is the module that lets an AI read and write Notion, in the
// chats that are connected to it. The operator connects them, or the people there.
package notion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	moduleName = "notion"
	about      = "Reads and writes Notion, in the chats that are connected to it."

	timeout = 30 * time.Second

	// version fixes the shape of what Notion answers.
	version = "2026-12-01"
)

var (
	errTokens = errors.New("NOTION_TOKENS needs a name for each token, such as work=TOKEN,home=TOKEN")

	errNotConnected = messaging.Refuse("This chat is not connected to Notion. " +
		"Whoever runs the bot can connect it on the bot's website.")
	errUnlinked   = messaging.Refuse("This chat is not connected to Notion. Ask me to connect it, and I send a link for that.")
	errExpired    = messaging.Refuse("Notion no longer lets me in from this chat. Ask me to connect it again.")
	errUnreadable = messaging.Refuse("The bot can no longer read this connection. Connect the other chat anew.")
	errOperators  = messaging.Refuse("Whoever runs the bot connected this chat to Notion, and can change that on the bot's website.")
)

type notion struct {
	database *sql.DB
	address  string
	// workspaces are the connections to Notion, by the names that the operator chose.
	workspaces map[string]api
	// login is nil in a bot where only the operator connects chats.
	login *login
	// renewing keeps two answers from renewing the same key.
	renewing sync.Mutex
}

// New is a module.New. NOTION_TOKENS has the tokens of the operator's connections
// to Notion. NOTION_CLIENT_ID and NOTION_CLIENT_SECRET are the keys of a public
// connection, with which people connect their own chats. Without either, the
// module has nothing to offer.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	tokens, err := readTokens(host.Env.String("NOTION_TOKENS", ""))
	if err != nil {
		return module.Module{}, err
	}

	address := host.Env.String("NOTION_API_URL", "https://api.notion.com/v1")

	entrance, err := newLogin(host, address)
	if err != nil {
		return module.Module{}, err
	}

	if len(tokens) == 0 && entrance == nil {
		host.Log.InfoContext(ctx, "notion disabled: NOTION_TOKENS and NOTION_CLIENT_ID are empty")

		return module.Module{Name: moduleName, About: about, Needs: "NOTION_TOKENS or NOTION_CLIENT_ID"}, nil
	}

	err = createChats(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &notion{database: host.Database, address: address, workspaces: map[string]api{}, login: entrance}
	for name, token := range tokens {
		feature.workspaces[name] = feature.open(token)
	}

	built := module.Module{
		Name:     moduleName,
		About:    about,
		Tools:    feature.tools(),
		Knows:    feature.knows,
		Page:     feature.page(),
		OnDelete: forgetChat,
		Carries:  []module.Cargo{feature.cargo()},
	}

	if entrance != nil {
		built.Tools = append(built.Tools, feature.loginTools()...)
		built.Hooks = []module.Hook{{Pattern: "GET " + callbackPath, Public: true, Handle: feature.callback}}
	}

	return built, nil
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

func (n *notion) open(token string) api {
	return api{Client: rest.Client{
		HTTP:   &http.Client{Timeout: timeout},
		URL:    n.address,
		Header: http.Header{"Authorization": {"Bearer " + token}, "Notion-Version": {version}},
	}}
}

// workspaceOf is the connection of the chat of msg.
func (n *notion) workspaceOf(ctx context.Context, msg messaging.Message) (api, error) {
	found, err := n.find(ctx, msg.Chat)
	if err != nil {
		return api{}, err
	}

	if found.isOwn() && n.login != nil {
		return n.ownWorkspace(msg.Chat, found)
	}

	workspace, ok := n.workspaces[found.workspace]

	switch {
	case ok && !found.isOwn():
		return workspace, nil
	case n.login != nil:
		return api{}, errUnlinked
	default:
		return api{}, errNotConnected
	}
}

func (n *notion) ownWorkspace(chat messaging.Address, found connected) (api, error) {
	access, err := n.login.vault.Open(accessOf(chat), found.access)
	if err != nil {
		return api{}, errExpired
	}

	workspace := n.open(access)
	workspace.renew = func(ctx context.Context) (api, error) {
		renewed, err := n.renew(ctx, chat, access)

		return n.open(renewed), err
	}

	return workspace, nil
}

// knows tells the AI whether chat is connected, so that it offers the link only
// where one is missing.
func (n *notion) knows(ctx context.Context, chat messaging.Address) (string, error) {
	found, err := n.find(ctx, chat)
	if err != nil {
		return "", err
	}

	if found.workspace == "" {
		if n.login == nil {
			return "", nil
		}

		return "This chat is not connected to Notion. When someone wants something from there, offer connect_notion.", nil
	}

	return fmt.Sprintf("This chat is connected to Notion (%q). You see only the pages that were shared with you. "+
		"When one is missing, say that, and not that it does not exist.", found.workspace), nil
}
