package command_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/command"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	member messaging.Address = "51900000002@s.whatsapp.net"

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

type refusing struct{}

func (refusing) Name() string { return "refuse" }
func (refusing) Info() command.Info {
	return command.Info{Description: "Always refuses", Usage: "!refuse"}
}

func (refusing) Run(_ context.Context, _ messaging.Message, args string, _ *messaging.Chat) error {
	if args == "denied" {
		return messaging.Deny("Not you.")
	}

	return messaging.Refuse("Not like that.")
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

// runBot runs a router behind a bot on a fake client until the
// test ends.
func runBot(t *testing.T, inFlight int, recorder bot.Recorder) *fake.Client {
	t.Helper()

	client := fake.New()
	router := command.NewRouter("!", echo{}, broken{}, refusing{})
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

// chat delivers one message per text from member to the router and returns the
// client and each message's outcome once the router has finished with all of
// them.
func chat(t *testing.T, texts ...string) (*fake.Client, []error) {
	t.Helper()

	results := &handled{done: make(chan struct{}, len(texts))}
	client := runBot(t, len(texts), results)

	for _, text := range texts {
		client.Deliver(messaging.Message{Sender: member, Text: text})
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

	client, outcomes := chat(t, "!echo  hello\nworld  ")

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

func TestFailingCommandReactsAndReportsTheError(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, "!broken")

	if !errors.Is(outcomes[0], errBroken) {
		t.Errorf("handler outcome = %v, want the command's error", outcomes[0])
	}

	if got := emojis(client.Reactions()); !slices.Equal(got, []string{"❌"}) {
		t.Errorf("reactions = %v, want ❌", got)
	}
}

func TestRefusalsReactAndAnswer(t *testing.T) {
	t.Parallel()

	cases := []struct{ name, text, reaction, notice string }{
		{"a request that cannot be done", "!refuse", "❌", "Not like that."},
		{"a request without the permission", "!refuse denied", "🚫", "Not you."},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			client, outcomes := chat(t, scenario.text)

			if outcomes[0] != nil {
				t.Fatalf("handler failed: %v", outcomes[0])
			}

			if got := emojis(client.Reactions()); !slices.Equal(got, []string{scenario.reaction}) {
				t.Errorf("reactions = %v, want %s", got, scenario.reaction)
			}

			if got := texts(client.Sent()); !slices.Equal(got, []string{scenario.notice}) {
				t.Errorf("sent %q, want %q", got, scenario.notice)
			}
		})
	}
}

func TestUnknownCommandsAreIgnored(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, "!nothing", "!héllo", "!!")

	for _, outcome := range outcomes {
		if outcome != nil {
			t.Errorf("handler failed: %v", outcome)
		}
	}

	if len(client.Reactions()) != 0 || len(client.Sent()) != 0 {
		t.Errorf("router replied: reactions %v, sent %v", client.Reactions(), client.Sent())
	}
}

func TestMessagesWithoutThePrefixAreIgnored(t *testing.T) {
	t.Parallel()

	client, outcomes := chat(t, "hello", "echo hi", "!", "  ! ")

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

	client, _ := chat(t, "!help")

	want := "Available commands:\n\n" +
		"• `!echo` - Repeat the text\n" +
		"• `!broken` - Always fails\n" +
		"• `!refuse` - Always refuses\n" +
		"\nUse `!help <command>` for detailed usage."
	if got := texts(client.Sent()); !slices.Equal(got, []string{want}) {
		t.Errorf("help sent %q, want %q", got, want)
	}
}

func TestHelpDescribesOneCommand(t *testing.T) {
	t.Parallel()

	client, _ := chat(t, "!help echo extra", "!help help", "!help nope")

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

	client, _ := chat(t, "!help echo\nextra", "!help echo\textra")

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

	command.NewRouter("!", echo{}, echo{})
}

func TestCommandNamedHelpIsRejected(t *testing.T) {
	t.Parallel()

	defer func() {
		if recover() == nil {
			t.Error("NewRouter accepted a command named help")
		}
	}()

	command.NewRouter("!", helpImpostor{})
}

type helpImpostor struct{ broken }

func (helpImpostor) Name() string { return "help" }
