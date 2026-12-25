package notion_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/notion"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	reads = `use read_notion_page {"page": "` + page + `"}`

	// firstCode is what Notion hands to whoever shares pages.
	firstCode = "first-code"
)

// gate is a Notion that lets in only the newest key it gave, and takes each code
// and refresh key once.
type gate struct {
	test  *testing.T
	mutex sync.Mutex
	given int
	// takes is the code or the refresh key that works now.
	takes string
	// isExpired refuses the newest key too.
	isExpired bool
}

func newGate(t *testing.T) (door *gate, address string) {
	t.Helper()

	door = &gate{test: t, takes: firstCode}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", door.trade)
	mux.HandleFunc("GET /pages/"+page+"/markdown", door.read)
	mux.HandleFunc("GET /comments", func(writer http.ResponseWriter, _ *http.Request) {
		door.send(writer, `{"results": []}`)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return door, server.URL
}

func (g *gate) trade(writer http.ResponseWriter, req *http.Request) {
	g.mutex.Lock()
	defer g.mutex.Unlock()

	var asked map[string]string

	id, secret, _ := req.BasicAuth()
	err := json.NewDecoder(req.Body).Decode(&asked)

	if err != nil || id != "id" || secret != "secret" || asked["code"]+asked["refresh_token"] != g.takes {
		http.Error(writer, `{"error": "invalid_grant"}`, http.StatusBadRequest)

		return
	}

	g.given++
	g.isExpired = false
	g.takes = fmt.Sprintf("refresh-%d", g.given)

	g.send(writer, fmt.Sprintf(`{"access_token": "key-%d", "refresh_token": %q, "workspace_name": "Cats"}`, g.given, g.takes))
}

func (g *gate) send(writer io.Writer, body string) {
	_, err := io.WriteString(writer, body)
	if err != nil {
		g.test.Error(err)
	}
}

func (g *gate) read(writer http.ResponseWriter, req *http.Request) {
	g.mutex.Lock()
	defer g.mutex.Unlock()

	if g.isExpired || req.Header.Get("Authorization") != fmt.Sprintf("Bearer key-%d", g.given) {
		http.Error(writer, `{"status": 401}`, http.StatusUnauthorized)

		return
	}

	g.send(writer, `{"markdown": "Buy milk"}`)
}

// expire ends the newest key. Without canRenew, its refresh key ends too.
func (g *gate) expire(canRenew bool) {
	g.mutex.Lock()
	defer g.mutex.Unlock()

	g.isExpired = true
	if !canRenew {
		g.takes = "nothing"
	}
}

func newOpenRoom(t *testing.T, address string, opts ...botkittest.Option) *botkittest.Room {
	t.Helper()

	return botkittest.NewServer(t, botkit.Bot{
		Name: "helper", Platforms: []messaging.Platform{discord.Platform()},
		Modules: []module.New{botkittest.Puppet, notion.New}, Site: true,
	}, append([]botkittest.Option{
		botkittest.StartingAt(time.Now()),
		botkittest.Setting("NOTION_API_URL", address),
		botkittest.Setting("NOTION_CLIENT_ID", "id"),
		botkittest.Setting("NOTION_CLIENT_SECRET", "secret"),
		botkittest.Setting("BOTKIT_HTTP_ADDR", "127.0.0.1:0"),
		botkittest.Setting("BOTKIT_HTTP_URL", "https://bot.example.org"),
		botkittest.Setting("BOTKIT_SITE_PASSWORD", "a-password-of-the-test"),
	}, opts...)...)
}

// askLink has the bot make a link, and is the code that Notion hands back.
func askLink(t *testing.T, room *botkittest.Room) string {
	t.Helper()

	said := room.Write("ana", `use connect_notion {}`).Text()

	link, err := url.Parse(regexp.MustCompile(`http\S+`).FindString(said))
	if err != nil {
		t.Fatal(err)
	}

	if got := link.Query().Get("redirect_uri"); got != "https://bot.example.org/notion/callback" {
		t.Fatalf("the bot said %q, and Notion would send people back to %q", said, got)
	}

	return link.Query().Get("state")
}

func openCallback(t *testing.T, room *botkittest.Room, state string) (int, botkittest.Answer) {
	t.Helper()

	address := "/notion/callback?" + url.Values{"code": {firstCode}, "state": {state}}.Encode()
	page, answer := room.Request(httptest.NewRequestWithContext(t.Context(), http.MethodGet, address, nil))

	return page.Code, answer
}

func expectSaid(t *testing.T, room *botkittest.Room, use, want string) {
	t.Helper()

	if got := room.Write("ana", use).Text(); !strings.Contains(got, want) {
		t.Errorf("%s: got %q, want %q in it", use, got, want)
	}
}

func TestPeopleConnectTheirChatWithALink(t *testing.T) {
	t.Parallel()

	_, address := newGate(t)
	room := newOpenRoom(t, address)

	expectSaid(t, room, reads, "error: This chat is not connected to Notion. Ask me")

	state := askLink(t, room)

	code, answer := openCallback(t, room, state)
	if code != http.StatusOK || !strings.Contains(answer.Text(), "connected to Notion: Cats") {
		t.Errorf("the link answered %d, and the chat read %q", code, answer.Text())
	}

	expectSaid(t, room, reads, "Buy milk")

	if code, _ := openCallback(t, room, state); code != http.StatusBadRequest {
		t.Errorf("the link answered %d the second time", code)
	}

	expectSaid(t, room, `use disconnect_notion {}`, "Disconnected.")
	expectSaid(t, room, reads, "error: This chat is not connected")
}

func TestALinkToNotionExpires(t *testing.T) {
	t.Parallel()

	_, address := newGate(t)
	room := newOpenRoom(t, address, botkittest.StartingAt(time.Now().Add(-time.Hour)))

	if code, _ := openCallback(t, room, askLink(t, room)); code != http.StatusBadRequest {
		t.Errorf("a link of an hour ago answered %d", code)
	}

	expectSaid(t, room, reads, "error: This chat is not connected")
}

func TestAKeyOfNotionIsRenewed(t *testing.T) {
	t.Parallel()

	door, address := newGate(t)
	room := newOpenRoom(t, address)
	openCallback(t, room, askLink(t, room))

	// The second time needs the refresh key that came with the first renewal.
	for range 2 {
		door.expire(true)
		expectSaid(t, room, reads, "Buy milk")
	}

	door.expire(false)
	expectSaid(t, room, reads, "error: Notion no longer lets me in")
}

func TestAConnectionMovesWithItsKeys(t *testing.T) {
	t.Parallel()

	const (
		connection = "Notion connection"
		workspace  = "Cats"
	)

	door, address := newGate(t)
	room := newOpenRoom(t, address)
	other := room.In("announcements")

	openCallback(t, room, askLink(t, room))
	expectSaid(t, other, reads, "error: This chat is not connected")

	trip := module.Trip{From: "general", To: "announcements"}

	copied := trip
	copied.IsCopy = true

	if got := room.Carry(connection, workspace, copied); got != "It can be moved, but not copied." {
		t.Errorf("a copy was answered with %q", got)
	}

	if got := room.Carry(connection, workspace, trip); got != "" {
		t.Errorf("the move was refused: %s", got)
	}

	// The refresh key has to arrive too.
	door.expire(true)
	expectSaid(t, other, reads, "Buy milk")
	expectSaid(t, room, reads, "error: This chat is not connected")
}

func TestTheChatCannotChangeAConnectionOfTheOperator(t *testing.T) {
	t.Parallel()

	_, address := newGate(t)
	room := newOpenRoom(t, address, botkittest.Setting("NOTION_TOKENS", "work=key"))
	connect(t, room)

	for _, use := range []string{`use connect_notion {}`, `use disconnect_notion {}`} {
		expectSaid(t, room, use, "error: Whoever runs the bot connected this chat")
	}
}
