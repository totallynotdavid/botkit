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
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/internal/cli"
	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/sqlite"
	"github.com/risinghq/botkit/messaging"
)

// Room is a community with the bot in it. Its methods return once the bot has
// answered, and fail the test when the bot stopped.
type Room struct {
	t      testing.TB
	ctx    context.Context //nolint:containedctx // it ends with the bot, not with one call.
	server *fake.Server
	clock  *clock
	jobs   *jobs
	// channel is where members write.
	channel messaging.Address
	// token is what a request to a hook that is not public carries.
	token string
}

// Tag is how a member mentions the bot. A text that contains it tags the bot.
const Tag = fake.Tag

// Answer is what the bot did about one message, one new member, or the time that
// passed.
type Answer struct {
	Messages []Message
	// Reaction is the emoji the bot left on the message: ✅ when a command
	// worked, ❌ when it did not, and "" when the bot ignored it.
	Reaction string
	// ReactedTo is the ID of the message with the Reaction.
	ReactedTo string
	// Notified is the member whom the newest text notified without naming them, or
	// empty.
	Notified string
	// Read is set when the bot marked a message as read.
	Read bool
	// Deleted is set when the bot deleted a message.
	Deleted bool
	// Kicked and Banned are the members the bot removed.
	Kicked []string
	Banned []string
}

// Message is something the bot sent. An edited one has its last text. A test
// that needs a message of a member, for Room.Reply, makes one.
type Message struct {
	ID string
	// From is the member who wrote it, and empty for the bot.
	From string
	// To is the channel, or the person for a direct message.
	To   string
	Text string
	// Image is set when the message is a picture.
	Image *messaging.Image
	// Audio is set when the message is a voice message or another recording.
	Audio *messaging.Audio
	// Sticker is set when the message is a sticker.
	Sticker *messaging.Sticker
	// File is set when the message is a video or a document of the bot.
	File *messaging.File
	// Buttons are those under Text. A group has none: its Text names the commands.
	Buttons []messaging.Button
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
func NewServer(tb testing.TB, b botkit.Bot, opts ...Option) *Room {
	tb.Helper()

	server := fake.NewServer()

	return start(tb, b, server, server, opts)
}

// NewGroup runs b in a group that has only members, as WhatsApp has, until the
// test ends.
func NewGroup(tb testing.TB, b botkit.Bot, opts ...Option) *Room {
	tb.Helper()

	server := fake.NewServer()

	return start(tb, b, server, server.Group(), opts)
}

// In is the room with its members writing in chat, such as a channel the bot
// made.
func (r *Room) In(chat string) *Room {
	other := *r
	other.channel = messaging.Address(chat)

	return &other
}

// Sees reports whether member can see chat.
func (r *Room) Sees(member, chat string) bool {
	return r.server.Sees(messaging.Address(member), messaging.Address(chat))
}

// Write sends text to the channel general, or to the group, as the member from.
func (r *Room) Write(from, text string) Answer {
	r.t.Helper()

	return r.answer(func() { r.server.Deliver(r.written(from, text)) })
}

// WriteImage is Write for a picture, with its caption as the text.
func (r *Room) WriteImage(from string, img messaging.Image) Answer {
	r.t.Helper()

	message := r.written(from, img.Caption)
	message.Media = attached(Message{Image: &img})

	return r.answer(func() { r.server.Deliver(message) })
}

// WriteSticker is Write for a sticker, which has no text.
func (r *Room) WriteSticker(from string, sticker messaging.Sticker) Answer {
	r.t.Helper()

	message := r.written(from, "")
	message.Media = attached(Message{Sticker: &sticker})

	return r.answer(func() { r.server.Deliver(message) })
}

// Edit is Write for the new version of a message that from had written.
func (r *Room) Edit(from, text string) Answer {
	r.t.Helper()

	message := r.written(from, text)
	message.Edited = true

	return r.answer(func() { r.server.Deliver(message) })
}

// Tap presses the button labelled label under message, as the member from.
func (r *Room) Tap(from string, message Message, label string) Answer {
	r.t.Helper()

	for _, button := range message.Buttons {
		if button.Label != label {
			continue
		}

		var press messaging.Message
		if message.To == from {
			press = messaging.Message{Sender: messaging.Address(from), PushName: from, Text: button.Command}
		} else {
			press = r.In(message.To).written(from, button.Command)
		}

		press.Pressed = true

		return r.answer(func() { r.server.Deliver(press) })
	}

	r.t.Fatalf("botkittest: the message %q has no button %q", message.Text, label)

	return Answer{}
}

// Reply is Write, as an answer to the message quoted.
func (r *Room) Reply(from string, quoted Message, text string) Answer {
	r.t.Helper()

	message := r.written(from, text)
	message.Quoted = &messaging.Quoted{
		ID: quoted.ID, User: messaging.Address(quoted.From), FromBot: quoted.From == "", Text: quoted.Text,
		Media: attached(quoted),
	}

	if message.Quoted.FromBot {
		message.Quoted.User = fake.OwnAddress
	}

	message.Quoted.Sender = message.Quoted.User

	return r.answer(func() { r.server.Deliver(message) })
}

// WriteDirect sends text to the bot in private, as from.
func (r *Room) WriteDirect(from, text string) Answer {
	r.t.Helper()

	return r.answer(func() {
		r.server.Deliver(messaging.Message{Sender: messaging.Address(from), PushName: from, Text: text})
	})
}

// SpeakDirect sends a voice message to the bot in private, as from.
func (r *Room) SpeakDirect(from string, audio messaging.Audio) Answer {
	r.t.Helper()

	return r.answer(func() {
		r.server.Deliver(messaging.Message{
			Sender: messaging.Address(from), PushName: from, Media: attached(Message{Audio: &audio}),
		})
	})
}

// CloseDirect makes member take no message from the bot in private.
func (r *Room) CloseDirect(member string) {
	r.server.BlockDirect(messaging.Address(member))
}

// Join adds a member to the community.
func (r *Room) Join(name string) Answer {
	r.t.Helper()

	return r.answer(func() { r.server.Join(name) })
}

// Rename makes the bot read name when it looks member up.
func (r *Room) Rename(member, name string) {
	r.t.Helper()

	err := r.server.Rename(messaging.Address(member), name)
	if err != nil {
		r.t.Fatalf("rename %s: %v", member, err)
	}
}

// Gather makes members the ones in the call,and nobody else. With none, the
// call is empty. Only a server has calls.
func (r *Room) Gather(members ...string) Answer {
	r.t.Helper()

	people := make([]messaging.Address, 0, len(members))
	for _, member := range members {
		people = append(people, messaging.Address(member))
	}

	return r.answer(func() { r.server.Gather(people...) })
}

// Duties are what the bot asks a service's permissions for.
func (r *Room) Duties() messaging.Duties { return r.server.Duties() }

// Playing is the audio the bot plays in the call now, or nil.
func (r *Room) Playing() []byte { return r.server.Playing() }

// FinishPlaying lets what the bot plays come to its end.
func (r *Room) FinishPlaying() Answer {
	r.t.Helper()

	return r.answer(r.server.FinishPlaying)
}

// written is a message of from in the channel of the room.
func (r *Room) written(from, text string) messaging.Message {
	r.t.Helper()

	if r.channel != fake.General && !r.server.Sees(messaging.Address(from), r.channel) {
		r.t.Fatalf("botkittest: %s cannot write in %s", from, r.channel)
	}

	return messaging.Message{
		Chat: r.channel, Sender: messaging.Address(from), PushName: from,
		Group: true, Community: fake.Community, Text: text,
	}
}

// attached is the picture or the recording of message as the bot receives it, or
// nil without one.
func attached(message Message) *messaging.Media {
	switch {
	case message.Image != nil:
		return &messaging.Media{Kind: messaging.MediaImage, MIME: message.Image.MIME, Raw: message.Image.Data}
	case message.Audio != nil:
		return &messaging.Media{Kind: messaging.MediaAudio, MIME: message.Audio.MIME, Raw: message.Audio.Data}
	case message.Sticker != nil:
		return &messaging.Media{
			Kind: messaging.MediaSticker, MIME: "image/webp", Raw: message.Sticker.Data,
			Sound: attached(Message{Audio: message.Sticker.Sound}),
		}
	default:
		return nil
	}
}

func (r *Room) answer(act func()) Answer {
	r.t.Helper()

	sent, reactions := len(r.server.Sent()), len(r.server.Reactions())
	deleted, read := len(r.server.Deleted()), len(r.server.Read())
	kicked, banned := r.server.Removed()

	act()

	err := r.server.WaitForWork(r.ctx)
	if err != nil {
		r.t.Fatalf("botkittest: wait for the bot: %v", err)
	}

	err = r.server.WaitForStage(r.ctx)
	if err != nil {
		r.t.Fatalf("botkittest: %v", err)
	}

	var answer Answer

	ids, buttons := r.server.TextIDs(), r.server.Buttons()

	for i, message := range r.server.Sent()[sent:] {
		answer.Messages = append(answer.Messages, Message{
			ID: ids[sent+i], To: string(message.To), Text: message.Text,
			Image: message.Image, Audio: message.Audio, Sticker: message.Sticker, File: message.File,
			Buttons: buttons[sent+i],
		})
		answer.Notified = string(message.Notifies)
	}

	for _, reaction := range r.server.Reactions()[reactions:] {
		answer.Reaction, answer.ReactedTo = reaction.Emoji, reaction.MessageID
	}

	answer.Deleted = len(r.server.Deleted()) > deleted
	answer.Read = len(r.server.Read()) > read

	nowKicked, nowBanned := r.server.Removed()
	answer.Kicked = names(nowKicked[len(kicked):])
	answer.Banned = names(nowBanned[len(banned):])

	return answer
}

func names(members []messaging.Address) []string {
	named := make([]string, 0, len(members))
	for _, member := range members {
		named = append(named, string(member))
	}

	return named
}

// start runs bot over transport, which is server or a view of it, and waits until
// it is connected.
func start(tb testing.TB, bot botkit.Bot, server *fake.Server, transport messaging.Transport, opts []Option) *Room {
	tb.Helper()

	chosen := options{vars: make(map[string]string), start: time.Now()}
	for _, opt := range opts {
		opt(&chosen)
	}

	room := &Room{
		t: tb, server: server, clock: &clock{now: chosen.start}, jobs: &jobs{}, channel: fake.General,
		token: chosen.vars[config.KeyHTTPToken],
	}
	server.SetClock(room.Now)

	cmd := cli.ModuleBot(bot).Command()
	cmd.Store = []sqlite.Option{sqlite.WithoutSync()}
	cmd.StartJobs = room.jobs.take(chosen.start)
	cmd.AfterFunc = room.clock.afterFunc

	// Cleanups run last to first, so the directory goes after the bot has stopped.
	env := environment(filepath.Join(tb.TempDir(), "bot.db"), chosen.vars)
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

	room.ctx = ctx

	return room
}

// environment is the settings of a test, whatever the machine's are. The rate
// limit is out of reach of a test that writes many messages as one member, unless
// the test sets its own.
func environment(store string, own map[string]string) *config.Env {
	vars := map[string]string{config.KeyRateLimitRequests: "1000000"}
	maps.Copy(vars, own)
	vars[config.KeyStore] = store

	return config.New(func(key string) (string, bool) {
		value, found := vars[key]

		return value, found
	})
}
