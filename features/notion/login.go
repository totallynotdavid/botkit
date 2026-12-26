package notion

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	callbackPath = "/notion/callback"
	linkLasts    = 15 * time.Minute

	notConnected = "Not connected"
)

var (
	errLoginSettings = errors.New(
		"NOTION_CLIENT_ID also needs NOTION_CLIENT_SECRET, BOTKIT_HTTP_ADDR, BOTKIT_HTTP_URL and BOTKIT_SITE_PASSWORD")
	errNoAccess = errors.New("notion answered without a key")
)

// login lets the people in a chat connect a Notion of their own. It is nil without
// the keys of a public connection.
type login struct {
	vault *module.Vault
	log   *slog.Logger

	id, secret string
	// api is the address of Notion, and callback the one where it sends people back.
	api, callback string
}

func newLogin(host module.Host, address string) (*login, error) {
	made := &login{
		vault: host.Vault, log: host.Log, api: address, callback: host.URL + callbackPath,
		id: host.Env.String("NOTION_CLIENT_ID", ""), secret: host.Env.String("NOTION_CLIENT_SECRET", ""),
	}

	if made.id == "" {
		return nil, nil //nolint:nilnil // a bot without the keys has no login.
	}

	if made.secret == "" || host.URL == "" || host.Vault == nil {
		return nil, errLoginSettings
	}

	return made, nil
}

// grant is what Notion gives for a code, and again for each renewal.
type grant struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	Workspace string `json:"workspace_name"`
}

// ask trades a code or a refresh key for new keys.
func (l *login) ask(ctx context.Context, trade object) (grant, error) {
	keys := base64.StdEncoding.EncodeToString([]byte(l.id + ":" + l.secret))
	client := rest.Client{
		HTTP: &http.Client{Timeout: timeout}, URL: l.api,
		Header: http.Header{"Authorization": {"Basic " + keys}, "Notion-Version": {version}},
	}

	var given grant

	err := client.Ask(ctx, http.MethodPost, "/oauth/token", trade, &given)
	if err != nil {
		return grant{}, fmt.Errorf("ask Notion for access: %w", err)
	}

	if given.Access == "" {
		return grant{}, errNoAccess
	}

	return given, nil
}

// link is where somebody shares a Notion. The code comes back with them.
func (l *login) link(code string) string {
	return l.api + "/oauth/authorize?" + url.Values{
		"client_id": {l.id}, "response_type": {"code"}, "owner": {"user"}, "redirect_uri": {l.callback}, "state": {code},
	}.Encode()
}

// hashOf is what the database keeps of a code, so that a copy of it opens nothing.
func hashOf(code string) string {
	sum := sha256.Sum256([]byte(code))

	return hex.EncodeToString(sum[:])
}

// callback is the page where Notion sends whoever opened a link.
func (n *notion) callback(request *http.Request, transport messaging.Transport) (module.Response, error) {
	ctx, query := request.Context(), request.URL.Query()

	if query.Get("error") != "" {
		return notice(http.StatusOK, notConnected, "Nothing was shared. Ask the bot for another link if you change your mind."), nil
	}

	code, state := query.Get("code"), query.Get("state")
	if code == "" || state == "" {
		return notice(http.StatusBadRequest, notConnected, "This link is incomplete. Ask the bot for another one."), nil
	}

	joined, err := n.join(ctx, state, code)
	if errors.Is(err, sql.ErrNoRows) {
		return notice(http.StatusBadRequest, notConnected, "This link was used already, or is older than 15 minutes. "+
			"Ask the bot for another one."), nil
	}

	if err != nil {
		n.login.log.ErrorContext(ctx, "could not connect a chat to Notion", "error", err)

		return notice(http.StatusBadGateway, notConnected, "Notion did not finish the connection. Ask the bot for another link."), nil
	}

	_, err = transport.SendText(ctx, joined.chat, "This chat is now connected to Notion: "+joined.workspace+
		". Anyone here can have me read and change the pages that were shared.")
	if err != nil {
		n.login.log.WarnContext(ctx, "could not tell a chat that it is connected to Notion", "error", err)
	}

	return notice(http.StatusOK, "Connected", "The chat now reaches the pages you shared from "+joined.workspace+
		". You can close this tab."), nil
}

// join connects the chat of the link with state, for the code that Notion gave.
func (n *notion) join(ctx context.Context, state, code string) (connected, error) {
	chat, err := n.store.takeLink(ctx, hashOf(state), time.Now())
	if err != nil {
		return connected{}, err
	}

	given, err := n.login.ask(ctx, object{
		"grant_type": "authorization_code", "code": code, "redirect_uri": n.login.callback,
	})
	if err != nil {
		return connected{}, err
	}

	given.Workspace = cmp.Or(given.Workspace, "Notion")

	joined, err := n.login.seal(chat, given)
	if err != nil {
		return connected{}, err
	}

	return joined, n.store.put(ctx, joined)
}

func notice(status int, title, text string) module.Response {
	return module.Response{Status: status, Notice: &module.Notice{Title: title, Text: text}}
}

// seal is the connection of chat with what Notion gave for it.
func (l *login) seal(chat messaging.Address, given grant) (connected, error) {
	access, err := l.vault.Seal(accessOf(chat), given.Access)
	if err != nil {
		return connected{}, fmt.Errorf("seal the key of a chat: %w", err)
	}

	refresh, err := l.vault.Seal(refreshOf(chat), given.Refresh)
	if err != nil {
		return connected{}, fmt.Errorf("seal the key of a chat: %w", err)
	}

	return connected{chat: chat, workspace: given.Workspace, access: access, refresh: refresh}, nil
}

func accessOf(chat messaging.Address) string  { return "notion access " + string(chat) }
func refreshOf(chat messaging.Address) string { return "notion refresh " + string(chat) }

// renew trades the refresh key of chat for a new access key, unless another
// answer did so since the caller read old. Notion takes each refresh key once.
func (n *notion) renew(ctx context.Context, chat messaging.Address, old string) (string, error) {
	n.renewing.Lock()
	defer n.renewing.Unlock()

	found, err := n.store.find(ctx, chat)
	if err != nil {
		return "", err
	}

	access, err := n.login.vault.Open(accessOf(chat), found.access)
	if err != nil {
		return "", errExpired
	}

	if access != old {
		return access, nil
	}

	refresh, err := n.login.vault.Open(refreshOf(chat), found.refresh)
	if err != nil || refresh == "" {
		return "", errExpired
	}

	given, err := n.login.refresh(ctx, refresh)
	if err != nil {
		return "", err
	}

	renewed, err := n.login.seal(chat, given)
	if err != nil {
		return "", err
	}

	return given.Access, n.store.replace(ctx, found, renewed)
}

// refresh is the new keys for a refresh key, or errExpired when Notion takes it no
// longer.
func (l *login) refresh(ctx context.Context, key string) (grant, error) {
	given, err := l.ask(ctx, object{"grant_type": "refresh_token", "refresh_token": key})

	refused, isRefused := errors.AsType[*rest.StatusError](err)
	if isRefused && (refused.Code == http.StatusBadRequest || refused.Code == http.StatusUnauthorized) {
		return grant{}, errExpired
	}

	given.Refresh = cmp.Or(given.Refresh, key)

	return given, err
}

func (n *notion) loginTools() []module.Tool {
	return []module.Tool{{
		Name: "connect_notion",
		Description: "Make a link that connects this chat to a Notion workspace, when someone asks to connect or set up Notion. " +
			"Whoever opens it chooses in Notion which pages to share.",
		Place: module.InBoth,
		Run:   module.Takes(n.offer),
	}, {
		Name:        "disconnect_notion",
		Description: "End the connection of this chat to Notion, when someone asks for it.",
		Place:       module.InBoth,
		Run:         module.Takes(n.leave),
	}}
}

func (n *notion) offer(ctx context.Context, req module.Request, _ struct{}) (string, error) {
	chat := req.Message.Chat

	found, err := n.store.find(ctx, chat)
	if err != nil {
		return "", err
	}

	if found.workspace != "" && !found.isOwn() {
		return "", errOperators
	}

	code, now := rand.Text(), req.Message.Time

	err = n.store.addLink(ctx, hashOf(code), chat, now, now.Add(linkLasts))
	if err != nil {
		return "", err
	}

	said := "Send this link, complete: " + n.login.link(code) + "\nIt works once, for 15 minutes. Whoever opens it chooses the pages to share. " +
		"Everyone in this chat can then have you read and change those, and you reach no others."
	if found.workspace != "" {
		said += "\nThe chat is connected to " + found.workspace + " now. The link replaces that."
	}

	return said, nil
}

func (n *notion) leave(ctx context.Context, req module.Request, _ struct{}) (string, error) {
	chat := req.Message.Chat

	found, err := n.store.find(ctx, chat)
	if err != nil {
		return "", err
	}

	switch {
	case found.workspace == "":
		return "This chat was not connected to Notion.", nil
	case !found.isOwn():
		return "", errOperators
	}

	return "Disconnected. To take the bot out of Notion too, remove its connection in the settings of Notion.", n.store.drop(ctx, chat)
}
