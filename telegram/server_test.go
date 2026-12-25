package telegram_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/telegram"
)

const (
	token = "900:secret"
	soon  = 5 * time.Second

	groupID = "-1005"
	group   = messaging.Address(groupID + "@telegram")
	ana     = messaging.Address("11@telegram")
	luis    = messaging.Address("12@telegram")
	admin   = messaging.Address("20@telegram")
)

type object = map[string]any

// call is one request the bot made.
type call struct {
	method string
	fields map[string]string
	file   string
}

// service is a made-up Telegram.
type service struct {
	t        *testing.T
	database *sql.DB
	client   *telegram.Client
	events   chan messaging.Event
	updates  chan object

	mu sync.Mutex
	// answers replaces what a method answers. An answer that returns nil leaves
	// it to the service.
	answers map[string]func(call) object
	calls   []call
	members map[string]object
	next    int
	kind    string
}

func ok(result any) object { return object{"ok": true, "result": result} }

func refuse(code int, description string) object {
	return object{"ok": false, "error_code": code, "description": description}
}

func person(id int, name, username string) object {
	return object{"id": id, "is_bot": false, "first_name": name, "username": username}
}

func newService(t *testing.T) *service {
	t.Helper()

	made := &service{
		t: t, events: make(chan messaging.Event, 20),
		answers: map[string]func(call) object{}, kind: "supergroup", next: 100,
		members: map[string]object{
			"11": {"status": "member", "user": person(11, "Ana", "ana_p")},
			"12": {"status": "member", "user": person(12, "Luis", "")},
			"20": {"status": "administrator", "user": person(20, "Rosa", "rosa"), "can_restrict_members": true},
			"21": {"status": "creator", "user": person(21, "Eva", "eva")},
			"900": {
				"status": "administrator", "user": object{"id": 900, "is_bot": true, "username": "kit_bot"},
				"can_restrict_members": true,
			},
		},
	}

	database, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		closeErr := database.Close()
		if closeErr != nil {
			t.Error(closeErr)
		}
	})

	made.database = database
	made.start()

	return made
}

// connected returns a service whose bot is connected.
func connected(t *testing.T) *service {
	t.Helper()

	made := newService(t)

	err := made.connect(t.Context())
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	if _, ok := made.event().(messaging.Connected); !ok {
		t.Fatal("the first event is not Connected")
	}

	return made
}

func (s *service) serve(writer http.ResponseWriter, request *http.Request, updates <-chan object) {
	if path, isFile := strings.CutPrefix(request.URL.Path, "/file/bot"+token+"/"); isFile {
		writer.Header().Set("Content-Type", "application/octet-stream")

		_, err := io.WriteString(writer, "content of "+path) //nolint:gosec // a fake server, read by its own test.
		if err != nil {
			s.t.Error(err)
		}

		return
	}

	method, found := strings.CutPrefix(request.URL.Path, "/bot"+token+"/")
	if !found {
		s.write(writer, refuse(http.StatusNotFound, "Not Found"))

		return
	}

	made := call{method: method, fields: map[string]string{}}

	if request.ParseMultipartForm(1<<20) == nil { //nolint:gosec // only the test writes to it.
		for key, values := range request.MultipartForm.Value {
			made.fields[key] = values[0]
		}

		for _, files := range request.MultipartForm.File {
			made.file = files[0].Filename + ": " + s.content(files[0])
		}
	}

	s.mu.Lock()
	s.calls = append(s.calls, made)
	custom := s.answers[method]
	s.mu.Unlock()

	if custom != nil {
		if answer := custom(made); answer != nil {
			s.write(writer, answer)

			return
		}
	}

	if method == "getUpdates" {
		s.poll(writer, request, updates)

		return
	}

	s.write(writer, s.result(made))
}

func (s *service) content(file *multipart.FileHeader) string {
	opened, err := file.Open()
	if err != nil {
		s.t.Error(err)

		return ""
	}

	data, err := io.ReadAll(opened)
	if err != nil {
		s.t.Error(err)
	}

	return string(data)
}

// start gives the service a new client, as after a restart of the bot. Each
// client has its own updates, or the last poll of the one before could take one.
func (s *service) start() {
	s.t.Helper()

	updates := make(chan object, 20)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		s.serve(writer, request, updates)
	}))
	s.t.Cleanup(server.Close)

	client, err := telegram.New(s.t.Context(), token, s.database, slog.New(slog.DiscardHandler))
	if err != nil {
		s.t.Fatal(err)
	}

	client.UseServer(server.URL)
	s.t.Cleanup(client.Disconnect)

	s.client, s.updates = client, updates
}

func (s *service) connect(ctx context.Context) error {
	return s.client.Connect(ctx, func(event messaging.Event) { s.events <- event }) //nolint:wrapcheck // the tests look at it.
}

func (s *service) event() messaging.Event { //nolint:ireturn // the tests look at its type.
	s.t.Helper()

	select {
	case event := <-s.events:
		return event
	case <-time.After(soon):
		s.t.Fatal("no event arrived")

		return nil
	}
}

// receive delivers msg to the bot and returns what the bot makes of it.
func (s *service) receive(msg object) messaging.Event { //nolint:ireturn // as above.
	s.t.Helper()

	s.updates <- msg

	return s.event()
}

// answer replaces what method answers.
func (s *service) answer(method string, with func(call) object) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.answers[method] = with
}

// sent returns the requests of method.
func (s *service) sent(method string) []call {
	s.mu.Lock()
	defer s.mu.Unlock()

	var found []call

	for _, made := range s.calls {
		if made.method == method {
			found = append(found, made)
		}
	}

	return found
}

func (s *service) poll(writer http.ResponseWriter, request *http.Request, updates <-chan object) {
	select {
	case msg := <-updates:
		s.mu.Lock()
		s.next++
		number := s.next
		s.mu.Unlock()

		update := object{"update_id": number, "message": msg}
		for _, kind := range []string{"edited_message", "callback_query"} {
			if other, found := msg[kind]; found {
				update = object{"update_id": number, kind: other}
			}
		}

		s.write(writer, ok([]object{update}))
	case <-request.Context().Done():
	case <-time.After(20 * time.Millisecond):
		s.write(writer, ok([]object{}))
	}
}

func (s *service) result(made call) object {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch made.method {
	case "getMe":
		return ok(object{"id": 900, "is_bot": true, "first_name": "Kit", "username": "kit_bot"})
	case "getChat":
		return ok(object{
			"id": -1005, "type": s.kind, "title": "Reading club", "permissions": object{"can_send_messages": true},
		})
	case "getChatMember":
		found, isMember := s.members[made.fields["user_id"]]
		if !isMember {
			return refuse(http.StatusBadRequest, "Bad Request: PARTICIPANT_ID_INVALID")
		}

		return ok(found)
	case "getFile":
		return ok(object{"file_id": made.fields["file_id"], "file_path": "photos/" + made.fields["file_id"]})
	case "createChatInviteLink":
		return ok(object{"invite_link": "https://t.me/+abc"})
	case "sendMessage", "sendPhoto", "sendVideo", "sendDocument", "sendSticker", "sendVoice", "sendAudio", "sendPoll",
		"editMessageText":
		s.next++

		return ok(object{"message_id": s.next, "date": 1, "chat": object{"id": -1005, "type": s.kind}})
	default:
		return ok(true)
	}
}

func (s *service) write(writer http.ResponseWriter, answer object) {
	if code, failed := answer["error_code"].(int); failed {
		writer.WriteHeader(code)
	}

	err := json.NewEncoder(writer).Encode(answer)
	if err != nil {
		s.t.Logf("answer: %v", err)
	}
}

// fromAna is a message of Ana in the group.
func fromAna(more object) object {
	msg := object{
		"message_id": 7, "date": 1700000000, "from": person(11, "Ana", "ana_p"),
		"chat": object{"id": -1005, "type": "supergroup", "title": "Reading club"},
	}
	maps.Copy(msg, more)

	return msg
}
