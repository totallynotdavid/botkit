package notion_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/notion"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	page  = "11111111111111111111111111111111"
	tasks = "22222222222222222222222222222222"
	row   = "33333333333333333333333333333333"

	schema = `"Name": {"type": "title", "title": {}}, "Due": {"type": "date", "date": {}},
		"Points": {"type": "number", "number": {}}, "Made": {"type": "formula", "formula": {}},
		"State": {"type": "status", "status": {"options": [{"name": "To do"}, {"name": "Done"}]}}`
	values = `"Name": {"type": "title", "title": [{"plain_text": "Feed "}, {"plain_text": "the cat"}]},
		"Due": {"type": "date", "date": {"start": "2026-12-31", "end": null}}, "Points": {"type": "number", "number": 0},
		"State": {"type": "status", "status": {"name": "To do"}}, "Made": {"type": "formula", "formula": {}}`
)

// newNotion answers like Notion does. It sends what the bot writes to the
// channel, as "METHOD PATH BODY".
func newNotion(t *testing.T) (address string, written <-chan string) {
	t.Helper()

	changes := make(chan string, 1)
	mux := http.NewServeMux()

	answer := func(pattern, body string) {
		mux.HandleFunc(pattern, func(writer http.ResponseWriter, req *http.Request) {
			if req.Header.Get("Authorization") != "Bearer key" || req.Header.Get("Notion-Version") == "" {
				t.Errorf("%s came with the headers %v", req.URL, req.Header)
			}

			sent, err := io.ReadAll(req.Body)
			if err != nil {
				t.Error(err)
			}

			reads := req.Method == http.MethodGet || strings.HasSuffix(req.URL.Path, "/search") || strings.HasSuffix(req.URL.Path, "/query")
			if !reads {
				changes <- req.Method + " " + req.URL.Path + " " + string(sent)
			}

			_, err = io.WriteString(writer, body)
			if err != nil {
				t.Error(err)
			}
		})
	}

	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, `{"object": "error", "status": 404}`, http.StatusNotFound)
	})
	answer("POST /search", `{"results": [{"object": "data_source", "id": "source", "title": [{"plain_text": "Tasks"}],
		"properties": {`+schema+`}, "last_edited_time": "2026-12-01T00:00:00Z", "url": "link"},
		{"object": "page", "id": "`+row+`", "properties": {`+values+`}, "last_edited_time": "2026-12-01T00:00:00Z", "url": "link"}]}`)
	answer("GET /pages/"+page+"/markdown", `{"markdown": "Buy milk"}`)
	answer("GET /comments", `{"results": [{"created_time": "2026-12-02T00:00:00Z", "rich_text": [{"plain_text": "Oat?"}]}]}`)
	answer("GET /databases/"+tasks, `{"data_sources": [{"id": "source"}]}`)
	answer("GET /data_sources/source", `{"id": "source", "title": [{"plain_text": "Tasks"}], "properties": {`+schema+`}}`)
	answer("POST /data_sources/source/query", `{"results": [{"id": "`+row+`", "properties": {`+values+`}}], "has_more": true}`)
	answer("GET /pages/"+row, `{"id": "`+row+`", "properties": {`+values+`}}`)
	answer("PATCH /pages/"+row, `{}`)
	answer("PATCH /pages/"+page+"/markdown", `{}`)
	answer("POST /comments", `{}`)
	answer("POST /pages", `{"url": "https://notion.so/new"}`)

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server.URL, changes
}

func newRoom(t *testing.T, address string) *botkittest.Room {
	t.Helper()

	return botkittest.NewServer(t, botkit.Bot{
		Name: "helper", Platforms: []messaging.Platform{discord.Platform()},
		Modules: []module.New{botkittest.Puppet, notion.New},
	}, botkittest.Setting("NOTION_API_URL", address), botkittest.Setting("NOTION_TOKENS", "work=key"))
}

func connect(t *testing.T, room *botkittest.Room) {
	t.Helper()

	chat, err := json.Marshal(map[string]any{"Chat": room.Write("ana", `use search_notion {}`).Messages[0].To})
	if err != nil {
		t.Fatal(err)
	}

	room.Press("notion", "Connected chats", "Connect", "", string(chat))
}

func TestOnlyAConnectedChatReachesNotion(t *testing.T) {
	t.Parallel()

	address, _ := newNotion(t)
	room := newRoom(t, address)

	const reads = `use read_notion_page {"page": "https://notion.so/Shopping-` + page + `"}`

	if got := room.Write("ana", reads).Text(); !strings.HasPrefix(got, "error: This chat is not connected") {
		t.Errorf("before it is connected, the chat read %q", got)
	}

	connect(t, room)

	if got := room.Write("ana", reads).Text(); !strings.HasSuffix(got, "Buy milk\n\nComment of 2026-12-02: Oat?") {
		t.Errorf("once connected, the chat read %q", got)
	}
}

func TestAnAIReadsAndWritesNotion(t *testing.T) {
	t.Parallel()

	address, written := newNotion(t)
	room := newRoom(t, address)
	connect(t, room)

	for use, want := range map[string]string{
		`search_notion {"words": "tasks"}`: "database | Tasks | ID source | changed 2026-12-01 | link\n" +
			"page | Feed the cat | ID " + row + " | changed 2026-12-01 | link",
		`read_notion_database {"database": "` + tasks + `"}`: "- State: status, one of To do, Done\n\nRows, the last changed first:\n" +
			"- Name: Feed the cat | Due: 2026-12-31 | Points: 0 | State: To do | ID " + row + "\n(There are more rows.)",
		`read_notion_page {"page": "` + tasks + `"}`:                              "under Connections in the ••• menu of the page.",
		`change_notion_row {"row": "` + row + `", "values": ["Points=many"]}`:     `"many" is not a number.`,
		`change_notion_row {"row": "` + row + `", "values": ["Owner=Ana"]}`:       "The columns are: Due, Made, Name, Points, State.",
		`change_notion_row {"row": "` + row + `", "values": ["Made=2026-01-01"]}`: "The bot cannot write a column of the kind formula.",
	} {
		if got := room.Write("ana", "use "+use).Text(); !strings.HasSuffix(got, want) {
			t.Errorf("%s: got %q, want %q at the end", use, got, want)
		}
	}

	for use, want := range map[string]string{
		`change_notion_row {"row": "` + row + `", "values": ["State=Done", "Due="]}`: `PATCH /pages/` + row +
			` {"properties":{"Due":{"date":null},"State":{"status":{"name":"Done"}}}}`,
		`add_notion_row {"database": "` + tasks + `", "values": ["Name=Nap = good", "Points=2.5"]}`: `POST /pages {"parent":` +
			`{"data_source_id":"source","type":"data_source_id"},"properties":{"Name":{"title":[{"text":{"content":"Nap = good"}}]},"Points":{"number":2.5}}}`,
		`create_notion_page {"parent": "` + page + `", "title": "Plan", "text": "Sleep"}`: `POST /pages {"markdown":"# Plan\n\nSleep",` +
			`"parent":{"page_id":"` + page + `"}}`,
		`add_to_notion_page {"page": "` + page + `", "text": "Eggs"}`: `PATCH /pages/` + page + `/markdown {"insert_content":` +
			`{"content":"Eggs","position":{"type":"end"}},"type":"insert_content"}`,
		`comment_on_notion_page {"page": "` + page + `", "text": "Done"}`: `POST /comments {"markdown":"Done","parent":{"page_id":"` + page + `"}}`,
	} {
		answer := room.Write("ana", "use "+use).Text()

		select {
		case got := <-written:
			if got != want {
				t.Errorf("%s: wrote %s, want %s", use, got, want)
			}
		default:
			t.Errorf("%s wrote nothing, and said %q", use, answer)
		}
	}
}
