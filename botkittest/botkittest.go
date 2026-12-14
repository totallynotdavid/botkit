// Package botkittest runs a bot in a made-up community, so a test can write to
// it as its members and read the answers. Nothing reaches a messaging service.
//
//	func TestHello(t *testing.T) {
//		room := botkittest.NewServer(t, greeter())
//
//		got := room.Write("ana", "!hello")
//		if got.Text() != "Hello, ana!" {
//			t.Errorf("the bot said %q", got.Text())
//		}
//	}
//
// The members are owner, who may do everything, and ana and luis, who may not
// manage anything. Their names are also their addresses: "@ana" mentions ana.
package botkittest

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// Room is a community with the bot in it. Its methods return once the bot has
// answered, and fail the test when the bot stopped.
type Room struct {
	t      testing.TB
	ctx    context.Context //nolint:containedctx // it ends with the bot, not with one call.
	server *fake.Server
}

// Answer is what the bot did about one message or one new member.
type Answer struct {
	Messages []Message
	// Reaction is the emoji the bot left on the message: ✅ when a command
	// worked, ❌ when it did not, and "" when the bot ignored it.
	Reaction string
}

// Message is something the bot sent.
type Message struct {
	// To is the channel, or the person for a direct message.
	To   string
	Text string
	// Image is set when the bot sent a picture.
	Image *messaging.Image
}

// Text joins the texts the bot sent, one per line.
func (a Answer) Text() string {
	texts := make([]string, 0, len(a.Messages))
	for _, message := range a.Messages {
		texts = append(texts, message.Text)
	}

	return strings.Join(texts, "\n")
}

// NewServer runs b in a server with channels and roles, as Discord has, until
// the test ends. The channels are general, announcements and mod-log. The roles
// are gamers, and staff, which is above the bot's own.
func NewServer(tb testing.TB, b botkit.Bot) *Room {
	tb.Helper()

	server := fake.NewServer()

	return start(tb, b, server, server)
}

// NewGroup runs b in a group that has only members, as WhatsApp has, until the
// test ends.
func NewGroup(tb testing.TB, b botkit.Bot) *Room {
	tb.Helper()

	server := fake.NewServer()

	return start(tb, b, server, server.Group())
}

// Write sends text to the channel general, or to the group, as the member from.
func (r *Room) Write(from, text string) Answer {
	r.t.Helper()

	return r.answer(func() { r.server.Post(messaging.Address(from), fake.General, text) })
}

// WriteDirect sends text to the bot in private, as from.
func (r *Room) WriteDirect(from, text string) Answer {
	r.t.Helper()

	return r.answer(func() {
		r.server.Deliver(messaging.Message{Sender: messaging.Address(from), PushName: from, Text: text})
	})
}

// Join adds a member to the community.
func (r *Room) Join(name string) Answer {
	r.t.Helper()

	return r.answer(func() { r.server.Join(name) })
}

func (r *Room) answer(act func()) Answer {
	r.t.Helper()

	sent, reactions := len(r.server.Sent()), len(r.server.Reactions())

	act()

	err := r.server.WaitForWork(r.ctx)
	if err != nil {
		r.t.Fatalf("botkittest: wait for the bot: %v", err)
	}

	var answer Answer

	for _, message := range r.server.Sent()[sent:] {
		answer.Messages = append(answer.Messages, Message{
			To: string(message.To), Text: message.Text, Image: message.Image,
		})
	}

	for _, reaction := range r.server.Reactions()[reactions:] {
		answer.Reaction = reaction.Emoji
	}

	return answer
}

// start runs b over transport, which is server or a view of it, and waits until
// it is connected.
func start(tb testing.TB, b botkit.Bot, server *fake.Server, transport messaging.Transport) *Room {
	tb.Helper()

	cmd := cli.ModuleBot(b).Command()
	cmd.Store = []sqlite.Option{sqlite.WithoutSync()}

	// Cleanups run last to first, so the directory goes after the bot has stopped.
	env := environment(filepath.Join(tb.TempDir(), "bot.db"))
	open := func(context.Context, *sql.DB, *slog.Logger) (messaging.Transport, error) { return transport, nil }
	log := slog.New(slog.NewTextHandler(tb.Output(), nil))
	ctx, stop := context.WithCancelCause(tb.Context())
	stopped := make(chan error, 1)

	go func() {
		err := cli.Run(ctx, cmd, env, log, open)

		stop(err)

		stopped <- err
	}()

	tb.Cleanup(func() {
		stop(nil)

		err := <-stopped
		if err != nil && !errors.Is(err, context.Canceled) {
			tb.Errorf("botkittest: the bot stopped: %v", err)
		}
	})

	err := server.WaitConnected(ctx)
	if err != nil {
		tb.Fatalf("botkittest: start the bot: %v", context.Cause(ctx))
	}

	return &Room{t: tb, ctx: ctx, server: server}
}

// environment is the settings of a test, whatever the machine's are. The rate
// limit is out of reach of a test that writes many messages as one member.
func environment(store string) *config.Env {
	vars := map[string]string{config.KeyStore: store, config.KeyRateLimitRequests: "1000000"}

	return config.New(func(key string) (string, bool) {
		value, found := vars[key]

		return value, found
	})
}
