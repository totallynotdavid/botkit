package command_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/command"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	owner  messaging.Address = "51900000001@s.whatsapp.net"
	member messaging.Address = "51900000002@s.whatsapp.net"
	guest  messaging.Address = "51900000003@s.whatsapp.net"

	wait = 5 * time.Second

	echoName   = "echo"
	brokenName = "broken"
	echoHi     = "!echo hi"
)

var errBroken = errors.New("broken")

type echo struct{}

func (echo) Name() string { return echoName }

func (echo) Info() command.Info {
	return command.Info{Description: "Repeat the text", Usage: "!echo <text>", Examples: []string{echoHi}}
}

func (echo) Run(ctx context.Context, _ messaging.Message, args string, chat *messaging.Chat) error {
	err := chat.Send(ctx, args)
	if err != nil {
		return fmt.Errorf("echo: %w", err)
	}

	return nil
}

type broken struct{}

func (broken) Name() string       { return brokenName }
func (broken) Info() command.Info { return command.Info{Description: "Always fails", Usage: "!broken"} }

func (broken) Run(context.Context, messaging.Message, string, *messaging.Chat) error {
	return errBroken
}

// handled collects the outcome of every message the router finished or did not
// want.
type handled struct {
	mu       sync.Mutex
	outcomes []error
	done     chan struct{}
}

func (h *handled) Record(_ context.Context, name string, attrs ...slog.Attr) {
	if name != "message_handled" && name != "message_dropped" {
		return
	}

	var err error

	for _, attr := range attrs {
		if attr.Key == "error" {
			recorded, isError := attr.Value.Any().(error)
			if isError {
				err = recorded
			}
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.outcomes = append(h.outcomes, err)
	h.done <- struct{}{}
}

// newService returns an auth service over a temporary database with one owner
// and one member registered.
func newService(t *testing.T) *auth.Service {
	t.Helper()

	service, _ := newServiceAndDatabase(t)

	return service
}

func newServiceAndDatabase(t *testing.T) (*auth.Service, *sql.DB) {
	t.Helper()

	database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "auth.db"), sqlite.WithoutSync())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		closeErr := database.Close()
		if closeErr != nil {
			t.Errorf("close database: %v", closeErr)
		}
	})

	service, err := auth.New(t.Context(), database, auth.Rank{Name: "member", Level: 100, Commands: []string{"help", "echo", "broken"}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.SeedOwners(t.Context(), []string{string(owner)})
	if err != nil {
		t.Fatal(err)
	}

	err = service.RegisterUser(t.Context(), string(member), "member", "test")
	if err != nil {
		t.Fatal(err)
	}

	return service, database
}

// runBot runs the router over service behind a bot on a fake client until the
// test ends.
func runBot(t *testing.T, service *auth.Service, inFlight int, recorder bot.Recorder) *fake.Client {
	t.Helper()

	client := fake.New()
	router := command.NewRouter("!", service, echo{}, broken{})
	runtime := bot.New(client, router, slog.New(slog.DiscardHandler), bot.Options{Recorder: recorder, MaxInFlight: inFlight, Groups: true})

	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})

	var runErr error

	go func() {
		defer close(stopped)

		runErr = runtime.Run(ctx)
	}()

	t.Cleanup(func() {
		cancel()
		<-stopped

		if !errors.Is(runErr, context.Canceled) {
			t.Errorf("Run() = %v, want context canceled", runErr)
		}
	})

	err := client.WaitConnected(ctx)
	if err != nil {
		t.Fatal(err)
	}

	return client
}

// chat delivers one message per text from sender to the router and returns the
// client and each message's outcome once the router has finished with all of
// them.
func chat(t *testing.T, sender messaging.Address, texts ...string) (*fake.Client, []error) {
	t.Helper()

	return chatOver(t, newService(t), sender, texts...)
}

// chatOver is chat with the router checking permissions in service.
func chatOver(t *testing.T, service *auth.Service, sender messaging.Address, texts ...string) (*fake.Client, []error) {
	t.Helper()

	return deliver(t, service, messaging.Message{Sender: sender}, texts...)
}

// deliver is chatOver for a message shaped like template, which may be in a
// group.
func deliver(t *testing.T, service *auth.Service, template messaging.Message, texts ...string) (*fake.Client, []error) {
	t.Helper()

	results := &handled{done: make(chan struct{}, len(texts))}
	client := runBot(t, service, len(texts), results)

	for _, text := range texts {
		msg := template
		msg.Text = text

		client.Deliver(msg)
	}

	for range texts {
		select {
		case <-results.done:
		case <-time.After(wait):
			t.Fatal("the router did not finish every message")
		}
	}

	results.mu.Lock()
	defer results.mu.Unlock()

	return client, slices.Clone(results.outcomes)
}

func texts(sent []fake.Sent) []string {
	out := make([]string, 0, len(sent))
	for _, s := range sent {
		out = append(out, s.Text)
	}

	return out
}

func emojis(reactions []fake.Reaction) []string {
	out := make([]string, 0, len(reactions))
	for _, r := range reactions {
		out = append(out, r.Emoji)
	}

	return out
}

func TestRunsAllowedCommandWithArgs(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, member, "!echo  hello\nworld  ")

	if outcomes[0] != nil {
		t.Fatalf("handler failed: %v", outcomes[0])
	}

	if got := texts(client.Sent()); !slices.Equal(got, []string{"hello\nworld"}) {
		t.Errorf("sent %q, want the trimmed arguments with their line break", got)
	}

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"✅"}) {
		t.Errorf("reactions = %v, want ✅", got)
	}
}

func TestRankWithoutTheCommandIsDenied(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, member, "!admin now")

	if outcomes[0] != nil {
		t.Fatalf("handler failed: %v", outcomes[0])
	}

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"🚫"}) {
		t.Errorf("reactions = %v, want 🚫", got)
	}

	if got := texts(client.Sent()); len(got) != 1 || !strings.Contains(got[0], "`!admin`") {
		t.Errorf("sent %q, want a notice naming the command", got)
	}
}

func TestUnregisteredUserIsDeniedEveryCommand(t *testing.T) {
	t.Parallel()

	client, _ := chat(t, guest, echoHi, "!nothing")

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"🚫", "🚫"}) {
		t.Errorf("reactions = %v, want only 🚫", got)
	}

	for _, sent := range client.Sent() {
		if sent.Text == "hi" {
			t.Error("an unregistered user ran a command")
		}
	}
}

const (
	registeredGroup   messaging.Address = "120363000000000001@g.us"
	unregisteredGroup messaging.Address = "120363000000000002@g.us"
)

// denied asserts that the router refused with 🚫 and one notice containing
// wantText, and ran nothing.
func denied(t *testing.T, client *fake.Client, wantText string) {
	t.Helper()

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"🚫"}) {
		t.Errorf("reactions = %v, want 🚫", got)
	}

	sent := texts(client.Sent())
	if len(sent) != 1 || !strings.Contains(sent[0], wantText) {
		t.Errorf("sent %q, want one notice containing %q", sent, wantText)
	}
}

func TestDenialsNameTheReason(t *testing.T) {
	t.Parallel()

	service := newService(t)

	err := service.RegisterGroup(t.Context(), string(registeredGroup), string(owner))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		message  messaging.Message
		text     string
		wantText string
	}{
		{
			"unregistered user in a direct chat",
			messaging.Message{Sender: guest},
			echoHi,
			"You must be a registered user to use commands. Please",
		},
		{
			"unregistered user in a registered group",
			messaging.Message{Sender: guest, Group: true, Chat: registeredGroup},
			echoHi,
			"registered user to use commands in this group",
		},
		{
			"rank without the command",
			messaging.Message{Sender: member},
			"!admin now",
			"The command `!admin` is not available for your rank.",
		},
		{
			"rank without the command in a registered group",
			messaging.Message{Sender: member, Group: true, Chat: registeredGroup},
			"!admin now",
			"The command `!admin` is not available for your rank.",
		},
		{
			"unregistered group",
			messaging.Message{Sender: member, Group: true, Chat: unregisteredGroup},
			echoHi,
			"This group is not registered for bot usage.",
		},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			client, outcomes := deliver(t, service, scenario.message, scenario.text)

			if outcomes[0] != nil {
				t.Fatalf("handler failed: %v", outcomes[0])
			}

			denied(t, client, scenario.wantText)
		})
	}
}

func TestRegisteredGroupAllowsAPermittedUser(t *testing.T) {
	t.Parallel()

	service := newService(t)

	err := service.RegisterGroup(t.Context(), string(registeredGroup), string(owner))
	if err != nil {
		t.Fatal(err)
	}

	client, outcomes := deliver(t, service, messaging.Message{Sender: member, Group: true, Chat: registeredGroup}, echoHi)

	if outcomes[0] != nil {
		t.Fatalf("handler failed: %v", outcomes[0])
	}

	if got := texts(client.Sent()); !slices.Equal(got, []string{"hi"}) {
		t.Errorf("sent %q, want the reply in the group", got)
	}

	if sent := client.Sent(); len(sent) == 1 && sent[0].To != registeredGroup {
		t.Errorf("reply went to %q, want the group", sent[0].To)
	}

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"✅"}) {
		t.Errorf("reactions = %v, want ✅", got)
	}
}

func TestDirectChatNeedsNoGroupRegistration(t *testing.T) {
	t.Parallel()

	service := newService(t)

	client, _ := deliver(t, service, messaging.Message{Sender: member, Chat: member}, echoHi)

	if got := texts(client.Sent()); !slices.Equal(got, []string{"hi"}) {
		t.Errorf("sent %q, want the command to run", got)
	}
}

func TestGroupMessageWithoutAGroupIsRefused(t *testing.T) {
	t.Parallel()

	client, outcomes := deliver(t, newService(t), messaging.Message{Sender: member, Group: true}, echoHi)

	if !errors.Is(outcomes[0], command.ErrGroupWithoutID) {
		t.Errorf("handler outcome = %v, want ErrGroupWithoutID", outcomes[0])
	}

	if len(client.Sent()) != 0 {
		t.Errorf("sent %q, want nothing", texts(client.Sent()))
	}
}

func TestUnknownCommandFromAllowedUserFails(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, owner, "!nothing")

	if outcomes[0] != nil {
		t.Fatalf("handler failed: %v", outcomes[0])
	}

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"❌"}) {
		t.Errorf("reactions = %v, want ❌", got)
	}

	if got := texts(client.Sent()); len(got) != 1 || !strings.Contains(got[0], "`!nothing` not found") {
		t.Errorf("sent %q, want a not-found notice", got)
	}
}

func TestFailingCommandReactsAndReportsTheError(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, member, "!broken")

	if !errors.Is(outcomes[0], errBroken) {
		t.Errorf("handler outcome = %v, want the command's error", outcomes[0])
	}

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"❌"}) {
		t.Errorf("reactions = %v, want ❌", got)
	}
}

func TestPermissionErrorIsReported(t *testing.T) {
	t.Parallel()

	service, database := newServiceAndDatabase(t)

	err := database.Close()
	if err != nil {
		t.Fatal(err)
	}

	_, outcomes := chatOver(t, service, member, echoHi)

	if outcomes[0] == nil || !strings.Contains(outcomes[0].Error(), "check permission") {
		t.Errorf("handler outcome = %v, want the permission check's error", outcomes[0])
	}
}

func TestNameThatCannotBeACommandIsUnknown(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, member, "!héllo", "!!", "!"+strings.Repeat("a", 51))

	for _, outcome := range outcomes {
		if outcome != nil {
			t.Errorf("handler failed: %v", outcome)
		}
	}

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"❌", "❌", "❌"}) {
		t.Errorf("reactions = %v, want ❌ for each", got)
	}

	for _, sent := range texts(client.Sent()) {
		if !strings.Contains(sent, "not found") {
			t.Errorf("sent %q, want a not-found notice", sent)
		}
	}

	if len(client.Sent()) != 3 {
		t.Errorf("sent %d notices, want 3", len(client.Sent()))
	}
}

func TestMessagesWithoutThePrefixAreIgnored(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, member, "hello", "echo hi", "!", "  ! ")

	for _, outcome := range outcomes {
		if outcome != nil {
			t.Errorf("handler failed: %v", outcome)
		}
	}

	if len(client.Reactions()) != 0 || len(client.Sent()) != 0 {
		t.Errorf("router replied: reactions %v, sent %v", client.Reactions(), client.Sent())
	}
}

func TestHelpListsCommandsInOrderWithoutItself(t *testing.T) {
	t.Parallel()

	client, _ := chat(t, member, "!help")

	want := "Available commands:\n\n" +
		"• `!echo` - Repeat the text\n" +
		"• `!broken` - Always fails\n" +
		"\nUse `!help <command>` for detailed usage."
	if got := texts(client.Sent()); !slices.Equal(got, []string{want}) {
		t.Errorf("help sent %q, want %q", got, want)
	}
}

func TestHelpDescribesOneCommand(t *testing.T) {
	t.Parallel()

	client, _ := chat(t, member, "!help echo extra", "!help help", "!help nope")

	sent := texts(client.Sent())
	slices.Sort(sent)

	wantEcho := "`!echo`: Repeat the text\n\nUsage: `!echo <text>`\n\nExamples:\n`!echo hi`\n"

	if !slices.Contains(sent, wantEcho) {
		t.Errorf("no description of echo in %q", sent)
	}

	if !slices.ContainsFunc(sent, func(s string) bool {
		return strings.HasPrefix(s, "`!help`: ") && strings.Contains(s, "`!help [command]`")
	}) {
		t.Errorf("no description of help in %q", sent)
	}

	if !slices.ContainsFunc(sent, func(s string) bool { return strings.Contains(s, "`nope` not found") }) {
		t.Errorf("no not-found notice in %q", sent)
	}
}

func TestHelpNamesTheCommandUpToTheFirstWhitespace(t *testing.T) {
	t.Parallel()

	client, _ := chat(t, member, "!help echo\nextra", "!help echo\textra")

	for _, sent := range texts(client.Sent()) {
		if !strings.HasPrefix(sent, "`!echo`: ") {
			t.Errorf("help sent %q, want the description of echo", sent)
		}
	}

	if len(client.Sent()) != 2 {
		t.Errorf("sent %d messages, want 2", len(client.Sent()))
	}
}

func TestNewRouterPanicsOnDuplicateNames(t *testing.T) {
	t.Parallel()

	defer func() {
		if recover() == nil {
			t.Error("NewRouter accepted two commands named echo")
		}
	}()

	command.NewRouter("!", nil, echo{}, echo{})
}

func TestCommandNamedHelpIsRejected(t *testing.T) {
	t.Parallel()

	defer func() {
		if recover() == nil {
			t.Error("NewRouter accepted a command named help")
		}
	}()

	command.NewRouter("!", nil, helpImpostor{})
}

type helpImpostor struct{ broken }

func (helpImpostor) Name() string { return "help" }
