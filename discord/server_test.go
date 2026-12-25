package discord_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	api "github.com/disgoorg/disgo/discord"
	"github.com/gorilla/websocket"

	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/messaging"
)

// The made-up Discord has one server. Its everyone role has the server's ID.
const (
	guildID = "100"
	lobbyID = "200"
	botID   = "900"
	// newChannelID is the channel the server makes on request.
	newChannelID = "777"
	// The server deletes none of these: one is gone, one takes a permission the
	// bot lacks, and one shows the server's rules.
	goneChannelID   = "778"
	lockedChannelID = "779"
	rulesChannelID  = "780"
	// closedDMID is the direct channel of a member who takes no message.
	closedDMID = "781"
	// inviteCode is the code of the invite the server makes on request.
	inviteCode = "abc123"
	// refusedName is the channel name the server takes for invalid.
	refusedName = "???"
	// validToken starts with the bot's ID in base64, as Discord's tokens do.
	validToken = "OTAw.made.up" //nolint:gosec // it opens nothing.
)

// The members, named after what they may do.
const (
	owner  = "1"
	mod    = "2"
	plain  = "3"
	chief  = "4"
	junior = "5"
	helper = "6"
)

// The roles. Their positions are in roles.
const (
	roleGamers  = "300"
	roleManaged = "301"
	roleHelper  = "302"
	roleJunior  = "303"
	roleBot     = "304"
	roleMod     = "305"
	roleChief   = "306"
	roleNewer   = "307"
)

const moderation = api.PermissionManageGuild | api.PermissionManageRoles | api.PermissionModerateMembers |
	api.PermissionKickMembers

const (
	textChannel = api.ChannelTypeGuildText
	newsChannel = api.ChannelTypeGuildNews
)

type object = map[string]any

// service is a made-up Discord: the gateway and the few endpoints the client
// uses.
type service struct {
	url string
	// rejects is the close code the gateway answers a bot with, or 0.
	rejects int
	// botPermissions are those of the bot's role.
	botPermissions api.Permissions
	// channels are in the server besides the ones every test has.
	channels []object
	// holdsBack makes Discord refuse to pass a message on to other servers.
	holdsBack bool

	mu     sync.Mutex
	socket *websocket.Conn
	calls  []call
}

// call is one change the client asked for.
type call struct {
	method, path, body string
}

func (s *service) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if websocket.IsWebSocketUpgrade(request) {
		s.accept(writer, request)

		return
	}

	if request.URL.Path == "/gateway" {
		answer(writer, http.StatusOK, object{"url": "ws" + strings.TrimPrefix(s.url, "http")})

		return
	}

	id, isMember := strings.CutPrefix(request.URL.Path, "/guilds/"+guildID+"/members/")
	if isMember && request.Method == http.MethodGet {
		found, known := member(id)
		if !known {
			answer(writer, http.StatusNotFound, object{"code": 10007, "message": "Unknown Member"})

			return
		}

		answer(writer, http.StatusOK, found)

		return
	}

	s.change(writer, request)
}

// neverDone is Discord's error for a change it never makes to a channel.
func neverDone(endpoint, body string) (object, bool) {
	if endpoint == "POST /guilds/"+guildID+"/channels" && strings.Contains(body, refusedName) {
		return object{"code": 50035, "message": "Invalid Form Body"}, true
	}

	refused, known := map[string]object{
		"DELETE /channels/" + goneChannelID:          {"code": 10003, "message": "Unknown Channel"},
		"DELETE /channels/" + lockedChannelID:        {"code": 50013, "message": "Missing Permissions"},
		"DELETE /channels/" + rulesChannelID:         {"code": 50074, "message": "Cannot delete a required channel"},
		"POST /channels/" + closedDMID + "/messages": {"code": 50007, "message": "Cannot send messages to this user"},
	}[endpoint]

	return refused, known
}

// change records what the client asked for and answers as Discord would.
func (s *service) change(writer http.ResponseWriter, request *http.Request) {
	body, _ := io.ReadAll(request.Body) //nolint:errcheck // a short body fails the test that reads it.

	s.mu.Lock()
	s.calls = append(s.calls, call{method: request.Method, path: request.URL.Path, body: string(body)})
	s.mu.Unlock()

	if s.holdsBack && strings.HasSuffix(request.URL.Path, "/crosspost") {
		answer(writer, http.StatusForbidden, object{"code": 50013, "message": "Missing Permissions"})

		return
	}

	refused, known := neverDone(request.Method+" "+request.URL.Path, string(body))
	if known {
		answer(writer, http.StatusBadRequest, refused)

		return
	}

	if request.URL.Path == "/guilds/"+guildID+"/channels" {
		answer(writer, http.StatusCreated, channel(newChannelID, api.ChannelTypeGuildText, "book-club"))

		return
	}

	if request.Method == http.MethodPost || request.Method == http.MethodPatch {
		created := object{"id": "1", "code": inviteCode}

		path, inChannel := strings.CutPrefix(request.URL.Path, "/channels/")
		if inChannel {
			created["channel_id"], _, _ = strings.Cut(path, "/")
		}

		answer(writer, http.StatusOK, created)

		return
	}

	if strings.HasSuffix(request.URL.Path, "/commands") {
		answer(writer, http.StatusOK, []object{})

		return
	}

	writer.WriteHeader(http.StatusNoContent)
}

func (s *service) roles() []object {
	role := func(id, name string, position int, permissions api.Permissions) object {
		return object{"id": id, "name": name, "position": position, "permissions": strconv.FormatInt(int64(permissions), 10)}
	}

	managed := role(roleManaged, "integration", 2, 0)
	managed["managed"] = true

	return []object{
		role(guildID, "@everyone", 0, 0),
		role(roleGamers, "Gamers", 1, 0),
		managed,
		role(roleHelper, "Helper", 2, api.PermissionAdministrator),
		role(roleJunior, "Junior", 3, api.PermissionKickMembers),
		role(roleBot, "Plaza", 4, s.botPermissions),
		role(roleNewer, "Newer", 4, 0),
		role(roleMod, "Mod", 5, moderation),
		role(roleChief, "Chief", 6, api.PermissionAdministrator),
	}
}

func member(user string) (object, bool) {
	roles, known := map[string][]string{
		owner: {}, plain: {}, mod: {roleMod}, chief: {roleChief}, junior: {roleJunior}, helper: {roleHelper},
		botID: {roleBot},
	}[user]

	return object{"user": object{"id": user, "username": "user" + user, "bot": user == botID}, "roles": roles}, known
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body) //nolint:errcheck,errchkjson,gosec // the client reports a cut answer.
}

// accept plays the gateway's side: hello, then ready or a close after the bot
// identifies.
func (s *service) accept(w http.ResponseWriter, r *http.Request) {
	var upgrader websocket.Upgrader

	socket, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer socket.Close() //nolint:errcheck // the test is over.

	s.mu.Lock()
	s.socket = socket
	s.mu.Unlock()

	s.write(object{"op": 10, "d": object{"heartbeat_interval": 60_000}})

	for {
		var received struct {
			Op int `json:"op"`
		}

		err = socket.ReadJSON(&received)
		if err != nil {
			return
		}

		switch received.Op {
		case 1:
			s.write(object{"op": 11})
		case 2, 6:
			if s.rejects != 0 {
				notice := websocket.FormatCloseMessage(s.rejects, "no")
				socket.WriteControl(websocket.CloseMessage, notice, time.Now().Add(time.Second)) //nolint:errcheck,gosec // the test sees it.

				return
			}

			s.greet()
		}
	}
}

// greet writes both events at once. A test that sees READY may dispatch at any
// moment, and its event must come after the server.
func (s *service) greet() {
	s.write(dispatched("READY", object{
		"v": 10, "session_id": "one", "resume_gateway_url": "ws" + strings.TrimPrefix(s.url, "http"),
		"user":        object{"id": botID, "username": "plaza", "bot": true},
		"guilds":      []object{{"id": guildID, "unavailable": true}},
		"application": object{"id": botID, "flags": 0},
	}), dispatched("GUILD_CREATE", object{
		"id": guildID, "name": "Test", "owner_id": owner, "system_channel_id": lobbyID, "roles": s.roles(),
		"channels": append([]object{
			channel(lobbyID, textChannel, "general"), channel("201", textChannel, "twin"),
			channel("202", textChannel, "twin"), channel("203", api.ChannelTypeGuildVoice, "voice"),
		}, s.channels...),
	}))
}

func channel(id string, kind api.ChannelType, name string) object {
	return object{"id": id, "type": kind, "name": name, "guild_id": guildID}
}

// readOnly is channel where a role does not let the bot write.
func readOnly(made object) object {
	made["permission_overwrites"] = []object{{
		"id": roleBot, "type": 0, "allow": "0", "deny": strconv.FormatInt(int64(api.PermissionSendMessages), 10),
	}}

	return made
}

func (s *service) dispatch(name string, data object) {
	s.write(dispatched(name, data))
}

func dispatched(name string, data object) object {
	return object{"op": 0, "s": 1, "t": name, "d": data}
}

// write sends the frames with none from another goroutine between them.
func (s *service) write(frames ...object) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, frame := range frames {
		s.socket.WriteJSON(frame) //nolint:errcheck,gosec // a client that left fails the test that waits for it.
	}
}

// drop cuts the connection without a word, as a network does.
func (s *service) drop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.socket.Close() //nolint:errcheck,gosec // the cut is the point.
}

// made returns the changes the client asked for so far.
func (s *service) made() []call {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]call(nil), s.calls...)
}

func serve(t *testing.T) *service {
	t.Helper()

	made := &service{botPermissions: moderation | api.PermissionViewChannel | api.PermissionSendMessages}
	server := httptest.NewServer(made)
	t.Cleanup(server.Close)
	made.url = server.URL

	return made
}

// client returns a client of the made-up Discord and the events it emits.
func (s *service) client(token string) (client *discord.Client, handle func(messaging.Event), events <-chan messaging.Event) {
	client = discord.New(token, slog.New(slog.DiscardHandler))
	client.UseServer(s.url)

	received := make(chan messaging.Event, 16)

	return client, func(event messaging.Event) { received <- event }, received
}

// connect returns a client that offers commands and knows the server, and the
// events that follow.
func (s *service) connect(
	t *testing.T, commands ...messaging.CommandSpec,
) (client *discord.Client, received <-chan messaging.Event) {
	t.Helper()

	client, handle, received := s.client(validToken)
	client.OfferCommands(commands)

	err := client.Connect(t.Context(), handle)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(client.Disconnect)
	await[messaging.Connected](t, received)

	// The events come in order, so after this one the server is known.
	s.dispatch("MESSAGE_CREATE", message("1", "are you there?"))
	await[messaging.MessageReceived](t, received)

	return client, received
}

// await returns the next event, which must be an E.
func await[E messaging.Event](t *testing.T, received <-chan messaging.Event) E { //nolint:ireturn // E is the event's own type.
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	select {
	case event := <-received:
		wanted, ok := event.(E)
		if !ok {
			t.Fatalf("event = %#v, want a %T", event, wanted)
		}

		return wanted
	case <-ctx.Done():
		var wanted E

		t.Fatalf("no event came, want a %T", wanted)

		return wanted
	}
}

// message is what Discord sends when user 3 writes text in #general.
func message(id, text string) object {
	return object{
		"id": id, "channel_id": lobbyID, "guild_id": guildID, "type": 0, "content": text,
		"timestamp": "2026-03-02T12:00:00Z",
		"author":    object{"id": plain, "username": "user3", "global_name": "Ana"},
		"member":    object{"roles": []string{}, "nick": "Anita"},
	}
}
