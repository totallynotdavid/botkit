package team_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/bot/hub"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/internal/team"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	done    = "✅"
	refused = "🚫"

	token = "a token for the tests"

	finish   = "!done"
	open     = "!tasks"
	nothing  = "nothing to do"
	anaPhone = messaging.Address("51900000001@phone")

	invoice = `{"channel": "general", "to": "ana", "text": "Send the invoice"}`
)

var (
	errService = errors.New("the service is down")

	codeInReply = regexp.MustCompile("!link ([A-Z2-7]{8})`")
)

// tracked is a hub that counts the bot's work on the server, so the tests can
// wait for it.
type tracked struct {
	*hub.Hub

	work *fake.Client
}

func (h *tracked) BeginWork() { h.work.BeginWork() }
func (h *tracked) EndWork()   { h.work.EndWork() }

// office is the bot running on a server and on a phone service at once.
type office struct {
	*fake.Server

	phone *fake.Client
	url   string
}

func start(t *testing.T) *office {
	t.Helper()

	server, phone := fake.NewServer(), fake.New()
	onPhone := func(addr messaging.Address) bool { return strings.HasSuffix(string(addr), "@phone") }
	log := slog.New(slog.DiscardHandler)
	transport := &tracked{work: server.Client, Hub: hub.New(log,
		hub.Link{Name: "Server", Transport: server, Owns: func(addr messaging.Address) bool { return !onPhone(addr) }},
		hub.Link{Name: "Phone", Transport: phone, Owns: onPhone},
	)}

	database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "team.db"), sqlite.WithoutSync())
	if err != nil {
		t.Fatal(err)
	}

	host := module.Host{Database: database, Log: log, Prefix: "!"}

	built, err := module.Build(t.Context(), host, team.Bot().Modules...)
	if err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	runtime := bot.New(transport, built.App, log, bot.Options{Groups: true})

	go func() { stopped <- runtime.Run(ctx) }()

	listener := httptest.NewServer(cli.HookHandler(built.Hooks, token, transport, log))

	t.Cleanup(func() {
		listener.Close()
		stop()

		runErr := <-stopped
		if !errors.Is(runErr, context.Canceled) {
			t.Errorf("Run() = %v, want context canceled", runErr)
		}

		closeErr := database.Close()
		if closeErr != nil {
			t.Errorf("close database: %v", closeErr)
		}
	})

	for _, client := range []*fake.Client{server.Client, phone} {
		err = client.WaitConnected(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}

	return &office{Server: server, phone: phone, url: listener.URL}
}

// answer is what the bot wrote in the chat of a message, and its reaction.
type answer struct {
	text     string
	reaction string
}

// says writes in #general.
func (o *office) says(t *testing.T, from messaging.Address, text string) answer {
	t.Helper()

	return o.tell(t, o.Client, messaging.Message{
		Chat: fake.General, Sender: from, Group: true, Community: fake.Community, Text: text,
	})
}

// phones writes to the bot in private from Ana's phone.
func (o *office) phones(t *testing.T, text string) answer {
	t.Helper()

	return o.tell(t, o.phone, messaging.Message{Sender: anaPhone, Account: "Ana's phone", Text: text})
}

func (o *office) tell(t *testing.T, client *fake.Client, msg messaging.Message) answer {
	t.Helper()

	before := len(client.Sent())
	msg = client.Deliver(msg)

	err := o.WaitForWork(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var got answer
	for _, sent := range client.Sent()[before:] {
		got.text += sent.Text + "\n"
	}

	for _, reaction := range client.Reactions() {
		if reaction.MessageID == msg.ID {
			got.reaction = reaction.Emoji
		}
	}

	return got
}

// request sends body as another program and returns the answer.
func (o *office) request(t *testing.T, method, path, body string) (status int, answered map[string]any) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), method, o.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Authorization", "Bearer "+token)

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	content, err := io.ReadAll(response.Body)

	err = errors.Join(err, response.Body.Close())
	if err != nil {
		t.Fatal(err)
	}

	err = json.Unmarshal(content, &answered)
	if err != nil {
		t.Fatalf("%s %s answered %q: %v", method, path, content, err)
	}

	return response.StatusCode, answered
}

func (o *office) wantStatus(t *testing.T, method, path, body string, want int) map[string]any {
	t.Helper()

	status, answered := o.request(t, method, path, body)
	if status != want {
		t.Fatalf("%s %s %s = %d %v, want %d", method, path, body, status, answered, want)
	}

	return answered
}

func wantText(t *testing.T, what string, got answer, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(got.text, part) {
			t.Errorf("%s got %+v, want %q in the reply", what, got, part)
		}
	}
}

func wantReaction(t *testing.T, what string, got answer, want string) {
	t.Helper()

	if got.reaction != want {
		t.Errorf("%s got %+v, want %s", what, got, want)
	}
}

func TestAMemberDoesTheTaskAManagerGave(t *testing.T) {
	t.Parallel()

	chat := start(t)
	wantText(t, "a task", chat.says(t, fake.Owner, "!task @ana Send the invoice"), "@ana", "Send the invoice", "!done 1")

	list := chat.says(t, fake.Luis, open)
	wantText(t, "the list", list, "1. ana: Send the invoice")

	if strings.Contains(list.text, "@ana") {
		t.Errorf("the list %q mentions ana, want her left in peace", list.text)
	}

	wantReaction(t, "done", chat.says(t, fake.Ana, finish), done)
	wantText(t, "the list afterwards", chat.says(t, fake.Luis, open), nothing)
	wantText(t, "done twice", chat.says(t, fake.Ana, "!done 1"), "already done")
}

func TestOnlyAManagerActsOnTheTasksOfAnother(t *testing.T) {
	t.Parallel()

	chat := start(t)
	wantReaction(t, "a member's task for another", chat.says(t, fake.Luis, "!task @ana Do my work"), refused)
	wantText(t, "a task for oneself", chat.says(t, fake.Ana, "!task @ana Call the client"), "Call the client")
	wantReaction(t, "another member's done", chat.says(t, fake.Luis, "!done 1"), refused)
	wantReaction(t, "a member's webhook", chat.says(t, fake.Luis, "!webhook"), refused)
	wantReaction(t, "the manager's done", chat.says(t, fake.Owner, "!done 1"), done)
}

func TestDoneAsksWhichOfSeveralTasks(t *testing.T) {
	t.Parallel()

	chat := start(t)
	chat.says(t, fake.Owner, "!task @ana First")
	chat.says(t, fake.Owner, "!task @ana Second")

	wantText(t, "done without a number", chat.says(t, fake.Ana, finish), "2 tasks")
	wantReaction(t, "done with a number", chat.says(t, fake.Ana, "!done 2"), done)
	wantText(t, "the list", chat.says(t, fake.Ana, open), "1. ana: First")
}

func TestAProgramGivesATaskAndLearnsItIsDone(t *testing.T) {
	t.Parallel()

	chat := start(t)
	chat.wantStatus(t, http.MethodPost, "/tasks", invoice, http.StatusUnprocessableEntity)
	wantText(t, "webhook", chat.says(t, fake.Owner, "!webhook"), "`general`")

	before := len(chat.Sent())

	given := chat.wantStatus(t, http.MethodPost, "/tasks", invoice, http.StatusCreated)
	if given["id"] != 1.0 {
		t.Errorf("the answer is %v, want id 1", given)
	}

	sent := chat.Sent()[before:]
	if len(sent) != 1 || sent[0].To != fake.General || !strings.Contains(sent[0].Text, "@ana, task 1 is yours: Send the invoice") {
		t.Errorf("sent %+v, want ana told in %s", sent, fake.General)
	}

	if status := chat.wantStatus(t, http.MethodGet, "/tasks/1", "", http.StatusOK); status["done"] != false {
		t.Errorf("the new task is %v, want it open", status)
	}

	wantReaction(t, "done", chat.says(t, fake.Ana, finish), done)

	if status := chat.wantStatus(t, http.MethodGet, "/tasks/1", "", http.StatusOK); status["done"] != true {
		t.Errorf("the finished task is %v, want it done", status)
	}

	wantReaction(t, "webhook off", chat.says(t, fake.Owner, "!webhook off"), done)
	chat.wantStatus(t, http.MethodPost, "/tasks", invoice, http.StatusUnprocessableEntity)
}

func TestAProgramIsToldWhatIsWrongWithItsTask(t *testing.T) {
	t.Parallel()

	chat := start(t)
	chat.says(t, fake.Owner, "!webhook")

	for name, body := range map[string]string{
		"not JSON":       `send it`,
		"unknown field":  `{"channel": "general", "to": "ana", "text": "Hi", "due": "today"}`,
		"blank text":     `{"channel": "general", "to": "ana", "text": " "}`,
		"unknown member": `{"channel": "general", "to": "nobody", "text": "Hi"}`,
		"long text":      `{"channel": "general", "to": "ana", "text": "` + strings.Repeat("a", 5000) + `"}`,
	} {
		answered := chat.wantStatus(t, http.MethodPost, "/tasks", body, http.StatusUnprocessableEntity)
		if answered["error"] == "" {
			t.Errorf("%s got no reason", name)
		}
	}

	wantText(t, "the list", chat.says(t, fake.Ana, open), nothing)
}

func TestAProgramCannotReadTheTasksOfMembers(t *testing.T) {
	t.Parallel()

	chat := start(t)
	chat.says(t, fake.Owner, "!task @ana A private matter")

	for _, path := range []string{"/tasks/1", "/tasks/2", "/tasks/first"} {
		chat.wantStatus(t, http.MethodGet, path, "", http.StatusNotFound)
	}
}

func TestATaskNobodyWasToldAboutIsNotKept(t *testing.T) {
	t.Parallel()

	chat := start(t)
	chat.says(t, fake.Owner, "!webhook")

	chat.FailSends(errService)
	chat.wantStatus(t, http.MethodPost, "/tasks", invoice, http.StatusBadGateway)
	chat.FailSends(nil)

	wantText(t, "the list", chat.says(t, fake.Ana, open), nothing)
}

func TestAPersonFinishesATaskFromTheirOtherAccount(t *testing.T) {
	t.Parallel()

	chat := start(t)
	chat.says(t, fake.Owner, "!task @ana Send the invoice")
	chat.says(t, fake.Owner, "!task @luis Pay the rent")

	wantText(t, "the list before linking", chat.phones(t, open), nothing)
	wantText(t, "done before linking", chat.phones(t, "!done 1"), "There is no task 1")

	issued := codeInReply.FindStringSubmatch(chat.phones(t, "!link").text)
	if issued == nil {
		t.Fatal("!link gave no code")
	}

	private := messaging.Message{Sender: fake.Ana, Chat: "direct-with-ana", Account: "ana on Server"}
	for _, text := range []string{"!link " + issued[1], "!link confirm"} {
		private.Text = text
		chat.tell(t, chat.Client, private)
	}

	list := chat.phones(t, open)
	wantText(t, "the list", list, "Send the invoice")

	if strings.Contains(list.text, "rent") {
		t.Errorf("the list %q has a task of luis, want only ana's", list.text)
	}

	before := len(chat.Sent())

	wantText(t, "done with the task of another", chat.phones(t, "!done 2"), "There is no task 2")
	wantReaction(t, "done", chat.phones(t, finish), done)

	sent := chat.Sent()[before:]
	if len(sent) != 1 || sent[0].To != fake.General || !strings.Contains(sent[0].Text, "task 1 is done") {
		t.Errorf("sent %+v, want %s told that task 1 is done", sent, fake.General)
	}
}
