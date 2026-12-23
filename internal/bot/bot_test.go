package bot_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/bot"
	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/internal/ratelimit"
	"github.com/risinghq/botkit/messaging"
)

var errBoom = errors.New("boom")

func count(n *atomic.Int32) appFunc {
	return func(context.Context, messaging.Message, *messaging.Chat) error {
		n.Add(1)

		return nil
	}
}

func TestFiltersDropWhatTheOptionsExclude(t *testing.T) {
	t.Parallel()

	const unlisted = "chat"

	inGroup := bot.Options{Chats: []messaging.Address{group}}
	withAlice := bot.Options{OwnMessages: true, Chats: []messaging.Address{alice}}

	cases := []struct {
		name   string
		opts   bot.Options
		msg    messaging.Message
		reason string // "" when the app must get the message
	}{
		{"own message by default", bot.Options{}, messaging.Message{Sender: fake.OwnAddress, FromMe: true}, "from_me"},
		{"own message when enabled", bot.Options{OwnMessages: true}, messaging.Message{Sender: fake.OwnAddress, FromMe: true}, ""},
		{"group by default", bot.Options{}, messaging.Message{Sender: alice, Chat: group, Group: true}, ""},
		{"sender outside allow list", bot.Options{AllowOnly: []messaging.Address{bob}}, messaging.Message{Sender: alice}, "not_allowed"},
		{"sender on allow list", bot.Options{AllowOnly: []messaging.Address{bob}}, messaging.Message{Sender: bob}, ""},
		{"anyone when the allow list is empty", bot.Options{}, messaging.Message{Sender: alice}, ""},
		{"listed group", inGroup, messaging.Message{Sender: alice, Chat: group, Group: true}, ""},
		{"group off the chat list", inGroup, messaging.Message{Sender: alice, Chat: "other@g.us", Group: true}, unlisted},
		{"direct chat off the chat list", inGroup, messaging.Message{Sender: alice}, unlisted},
		{"channel of a listed community", inGroup, messaging.Message{Sender: alice, Chat: "channel", Group: true, Community: group}, ""},
		{"direct chat with a listed user", withAlice, messaging.Message{Sender: alice, Chat: "1@lid"}, ""},
		{"listed user in an unlisted group", withAlice, messaging.Message{Sender: alice, Chat: group, Group: true}, unlisted},
		{"own message to a listed user", withAlice, messaging.Message{Sender: fake.OwnAddress, Chat: alice, FromMe: true}, ""},
		// Someone who lists their own number must not have the bot answer in
		// every direct chat they write in.
		{"own message to an unlisted user", withAlice, messaging.Message{Sender: alice, Chat: bob, FromMe: true}, unlisted},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			var handled atomic.Int32

			env := start(t, count(&handled), scenario.opts)
			env.client.Deliver(scenario.msg)

			if got := len(env.rec.named("message_received")); got != 1 {
				t.Errorf("message_received recorded %d times, want 1", got)
			}

			if scenario.reason == "" {
				env.expectHandled(t)
			} else {
				env.expectDropped(t, scenario.reason, &handled)
			}
		})
	}
}

// expectHandled checks that the one delivered message reached the app.
func (r *rig) expectHandled(t *testing.T) {
	t.Helper()

	eventually(t, "message_handled", func() bool { return len(r.rec.named("message_handled")) == 1 })

	if reasons := r.rec.reasons(); len(reasons) != 0 {
		t.Errorf("accepted message was also dropped: %v", reasons)
	}
}

// expectDropped checks that the one delivered message was dropped for reason
// and never reached the app.
func (r *rig) expectDropped(t *testing.T, reason string, handled *atomic.Int32) {
	t.Helper()

	// Drops are recorded on the delivering goroutine, so no waiting.
	if reasons := r.rec.reasons(); !slices.Equal(reasons, []string{reason}) {
		t.Errorf("dropped for %v, want [%s]", reasons, reason)
	}

	if handled.Load() != 0 || len(r.rec.named("message_handled")) != 0 {
		t.Error("dropped message reached the app")
	}
}

// host greets whoever joins.
type host struct{ appFunc }

func (host) HandleJoin(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error {
	err := chat.Send(ctx, "welcome "+join.Name)
	if err != nil {
		return fmt.Errorf("greet: %w", err)
	}

	return nil
}

func TestJoinsOutsideTheChatListAreNotGreeted(t *testing.T) {
	t.Parallel()

	const other messaging.Address = "other@g.us"

	env := start(t, host{count(new(atomic.Int32))}, bot.Options{Chats: []messaging.Address{group}})

	env.client.Emit(messaging.MemberJoined{Community: other, Lobby: other, User: alice, Name: "alice"})
	env.client.Emit(messaging.MemberJoined{Community: group, Lobby: group, User: bob, Name: "bob"})

	// Stopping waits for the greetings that are running.
	eventually(t, "a greeting", func() bool { return len(env.client.Sent()) > 0 })
	env.stop()
	env.wait(t)

	sent := env.client.Sent()
	if len(sent) != 1 || sent[0].To != group || sent[0].Text != "welcome bob" {
		t.Errorf("sent %+v, want only bob greeted in the listed group", sent)
	}
}

func TestFiltersApplyInOrder(t *testing.T) {
	t.Parallel()

	var handled atomic.Int32

	env := start(t, count(&handled), bot.Options{AllowOnly: []messaging.Address{bob}})

	// Own and off the allow list: the first step names the drop.
	env.client.Deliver(messaging.Message{Sender: alice, Chat: group, Group: true, FromMe: true})
	env.client.Deliver(messaging.Message{Sender: alice, Chat: group, Group: true})

	if reasons := env.rec.reasons(); !slices.Equal(reasons, []string{"from_me", "not_allowed"}) {
		t.Errorf("dropped for %v, want [from_me not_allowed]", reasons)
	}
}

func TestRateLimitReactsAndNotifiesOncePerWindow(t *testing.T) {
	t.Parallel()

	var handled atomic.Int32

	limiter, err := ratelimit.NewLimiter(1, time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	env := start(t, count(&handled), bot.Options{Limiter: limiter})

	env.client.Deliver(direct(alice, "!one"))
	second := env.client.Deliver(direct(alice, "!two"))
	third := env.client.Deliver(direct(alice, "!three"))
	env.client.Deliver(direct(bob, "!four")) // another user has their own allowance

	eventually(t, "replies to the limited messages", func() bool {
		return len(env.client.Reactions()) == 2 && len(env.client.Sent()) == 1
	})
	eventually(t, "both allowed messages", func() bool { return handled.Load() == 2 })

	if reasons := env.rec.reasons(); !slices.Equal(reasons, []string{reasonRateLimited, reasonRateLimited}) {
		t.Errorf("dropped for %v, want two rate_limited", reasons)
	}

	want := []fake.Reaction{
		{Chat: alice, MessageID: second.ID, Emoji: "⚠️"},
		{Chat: alice, MessageID: third.ID, Emoji: "⚠️"},
	}
	if reactions := env.client.Reactions(); !slices.Equal(sorted(reactions), sorted(want)) {
		t.Errorf("reactions = %+v, want %+v", reactions, want)
	}

	notice := env.client.Sent()[0]
	if notice.To != alice || notice.Text != "Too many requests. Please wait 3600 seconds." {
		t.Errorf("notice = %+v", notice)
	}
}

func sorted(reactions []fake.Reaction) []fake.Reaction {
	reactions = slices.Clone(reactions)
	slices.SortFunc(reactions, func(a, b fake.Reaction) int {
		if a.MessageID < b.MessageID {
			return -1
		}

		return 1
	})

	return reactions
}

// gauge tracks how many handlers run at once.
type gauge struct {
	running, peak atomic.Int32
}

func (g *gauge) enter() {
	now := g.running.Add(1)

	for {
		seen := g.peak.Load()
		if now <= seen || g.peak.CompareAndSwap(seen, now) {
			return
		}
	}
}

func (g *gauge) exit() { g.running.Add(-1) }

func TestMaxInFlightHolds(t *testing.T) {
	t.Parallel()

	const (
		limit    = 2
		messages = limit + bot.RefusalSlots // every refusal fits its bound and is answered
	)

	var (
		load    gauge
		handled atomic.Int32
	)

	release := make(chan struct{})

	app := appFunc(func(ctx context.Context, _ messaging.Message, _ *messaging.Chat) error {
		load.enter()
		defer load.exit()

		select {
		case <-release:
		case <-ctx.Done():
		}

		handled.Add(1)

		return nil
	})

	env := start(t, app, bot.Options{MaxInFlight: limit})

	for i := range messages {
		env.client.Deliver(direct(messaging.Address(fmt.Sprintf("519000010%02d@s.whatsapp.net", i)), "!work"))
	}

	eventually(t, "the slots to fill", func() bool { return load.running.Load() == limit })

	reasons := env.rec.reasons()
	if len(reasons) != messages-limit || slices.ContainsFunc(reasons, func(s string) bool { return s != reasonBusy }) {
		t.Errorf("dropped for %v, want %d busy", reasons, messages-limit)
	}

	eventually(t, "a reaction and a notice per refused message", func() bool {
		return len(env.client.Reactions()) == messages-limit && len(env.client.Sent()) == messages-limit
	})

	close(release)
	eventually(t, "the held handlers", func() bool { return handled.Load() == limit })

	// Freed slots take new messages. A slot is free only some time after its
	// handler is done, so the first of these may still be refused.
	for sender := messages; handled.Load() == limit; sender++ {
		if sender == 2*messages {
			t.Fatal("no message was handled after the slots freed")
		}

		env.client.Deliver(direct(messaging.Address(fmt.Sprintf("519000010%02d@s.whatsapp.net", sender)), "!again"))
		time.Sleep(10 * time.Millisecond)
	}

	if got := load.peak.Load(); got > limit {
		t.Errorf("%d handlers ran at once, limit %d", got, limit)
	}
}

// blockedReact is a Transport whose React holds until release is closed, and
// which counts how many Reacts are held at once.
type blockedReact struct {
	messaging.Transport

	release chan struct{}
	load    gauge
}

func (c *blockedReact) React(ctx context.Context, msg messaging.Message, emoji string) error {
	c.load.enter()
	defer c.load.exit()

	<-c.release

	err := c.Transport.React(ctx, msg, emoji)
	if err != nil {
		return fmt.Errorf("blocked reaction: %w", err)
	}

	return nil
}

func TestRefusalRepliesAreBounded(t *testing.T) {
	t.Parallel()

	const (
		limit   = 2
		refused = bot.RefusalSlots + 6
	)

	cases := []struct {
		name   string
		opts   bot.Options
		reason string
		// handled is how many messages reach the app, so how many are not refused.
		handled int
		// sender is who sends message i.
		sender func(i int) messaging.Address
	}{
		{
			name:    "busy",
			opts:    bot.Options{MaxInFlight: limit},
			reason:  reasonBusy,
			handled: limit,
			sender: func(i int) messaging.Address {
				return messaging.Address(fmt.Sprintf("519000010%02d@s.whatsapp.net", i))
			},
		},
		{
			name:    "rate limited",
			opts:    bot.Options{Limiter: hourlyLimiter(t, 1)},
			reason:  reasonRateLimited,
			handled: 1,
			sender:  func(int) messaging.Address { return alice },
		},
	}

	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			release := make(chan struct{})
			app := appFunc(func(context.Context, messaging.Message, *messaging.Chat) error {
				<-release

				return nil
			})

			var held *blockedReact

			env := startWrapped(t, app, scenario.opts, func(client *fake.Client) messaging.Transport {
				held = &blockedReact{Transport: client, release: release}

				return held
			})

			for i := range scenario.handled + refused {
				env.client.Deliver(direct(scenario.sender(i), "!flood"))
			}

			// The refusals beyond the bound are decided on the delivering goroutine.
			reasons := env.rec.reasons()
			if len(reasons) != refused || slices.ContainsFunc(reasons, func(s string) bool { return s != scenario.reason }) {
				t.Errorf("dropped for %v, want %d %s", reasons, refused, scenario.reason)
			}

			eventually(t, "the refusal replies to fill", func() bool { return held.load.running.Load() >= bot.RefusalSlots })

			// A reply that was refused a place would show up as one more Reacts
			// in flight. Give it the chance to.
			time.Sleep(50 * time.Millisecond)

			if got := held.load.peak.Load(); got != bot.RefusalSlots {
				t.Errorf("%d refusal replies ran at once, want %d", got, bot.RefusalSlots)
			}

			env.stop()
			close(release)

			err := env.result(t)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run() error = %v, want context.Canceled", err)
			}
		})
	}
}

func hourlyLimiter(t *testing.T, requests int) *ratelimit.Limiter {
	t.Helper()

	limiter, err := ratelimit.NewLimiter(requests, time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	return limiter
}

func TestHandlerOutcomeIsRecorded(t *testing.T) {
	t.Parallel()

	app := appFunc(func(_ context.Context, m messaging.Message, _ *messaging.Chat) error {
		switch m.Text {
		case "!fail":
			return errBoom
		case "!panic":
			panic("kaboom")
		default:
			return nil
		}
	})

	env := start(t, app, bot.Options{})

	for _, text := range []string{"!fail", "!panic", "!ok"} {
		env.client.Deliver(direct(alice, text))
	}

	eventually(t, "three handled messages", func() bool { return len(env.rec.named("message_handled")) == 3 })

	failures := env.rec.failures(t)
	if failures["boom"] != 1 || failures["handler panicked: kaboom"] != 1 || len(failures) != 2 {
		t.Errorf("recorded failures %v, want boom and the panic once each", failures)
	}

	if got := len(env.logs.at(slog.LevelError)); got != 3 { // two failures and the panic's stack
		t.Errorf("logged %d ERROR records, want 3", got)
	}
}

// failures counts the errors recorded with message_handled by message, and
// checks that every event carries a duration.
func (r *recorder) failures(t *testing.T) map[string]int {
	t.Helper()

	failures := map[string]int{}

	for _, e := range r.named("message_handled") {
		if e.attrs["duration"].Kind() != slog.KindDuration {
			t.Errorf("message_handled lacks a duration: %v", e.attrs)
		}

		msg, failed := e.attrs["error"]
		if failed {
			failures[msg.String()]++
		}
	}

	return failures
}

// replyAll answers with a download, a reaction, a text and an image, and stops
// at the first failure.
func replyAll(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	data, err := chat.Download(ctx, msg.Media)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}

	steps := []func() error{
		func() error { return chat.React(ctx, "✅") },
		func() error { return chat.Send(ctx, "got "+string(data)) },
		func() error {
			return chat.SendImage(ctx, messaging.Image{Data: data, MIME: "image/png", Caption: "echo"})
		},
	}

	for _, step := range steps {
		err = step()
		if err != nil {
			return err
		}
	}

	return nil
}

func TestChatRepliesToTheMessageChat(t *testing.T) {
	t.Parallel()

	env := start(t, appFunc(replyAll), bot.Options{})

	msg := env.client.Deliver(messaging.Message{
		Sender: alice,
		Chat:   group,
		Group:  true,
		Text:   "!echo",
		Media:  &messaging.Media{Kind: messaging.MediaImage, Raw: []byte("pixels")},
	})

	eventually(t, "the handler to finish", func() bool { return len(env.rec.named("message_handled")) == 1 })

	if reactions := env.client.Reactions(); !slices.Equal(reactions, []fake.Reaction{{Chat: group, MessageID: msg.ID, Emoji: "✅"}}) {
		t.Errorf("reactions = %+v", reactions)
	}

	sent := env.client.Sent()
	if len(sent) != 2 || sent[0].To != group || sent[0].Text != "got pixels" ||
		sent[1].To != group || sent[1].Image == nil || sent[1].Image.Caption != "echo" {
		t.Errorf("sent = %+v", sent)
	}

	if _, failed := env.rec.named("message_handled")[0].attrs["error"]; failed {
		t.Error("handler failed")
	}
}
