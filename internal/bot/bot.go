// Package bot is the runtime every bot shares. It filters what a
// messaging.Transport receives and runs an app's handlers.
package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/risinghq/botkit/internal/ratelimit"
	"github.com/risinghq/botkit/messaging"
)

const (
	// DefaultMaxInFlight applies when Options.MaxInFlight is not positive.
	DefaultMaxInFlight = 10

	// shutdownGrace is how long Run waits for handlers to return once they
	// have been told to stop.
	shutdownGrace = 10 * time.Second

	// refusalSlots bounds concurrent refusal replies only. A completed reply
	// returns its token, so a flood can still increase outbound traffic. The
	// fixed size keeps MaxInFlight from changing refusal concurrency.
	refusalSlots = 4

	// joinSlots bounds concurrent HandleJoin calls. It is apart from
	// MaxInFlight so a burst of joins leaves commands answered.
	joinSlots = 4

	// observeQueue is how many messages wait for a slow Observer. One that comes
	// when it is full is not observed, so the connection never waits.
	observeQueue = 1000

	// screenQueue is how many messages wait for a slow Screener. One that comes
	// when it is full is dropped: letting it pass unscreened would let a flood
	// through.
	screenQueue = 1000

	rateLimitReaction = "⚠️"
	busyNotice        = "Too many concurrent requests. Please try again later."
)

var (
	// ErrRunTwice is returned by Run on a Bot that has already run.
	ErrRunTwice = errors.New("bot: Run called more than once")

	// ErrHandlerPanic wraps what an App's Handle panicked with.
	ErrHandlerPanic = errors.New("handler panicked")
)

// Reasons recorded with message_dropped.
const (
	dropFromMe       = "from_me"
	dropChat         = "chat"
	dropNotAllowed   = "not_allowed"
	dropNotWanted    = "not_wanted"
	dropRateLimited  = "rate_limited"
	dropBusy         = "busy"
	dropScreened     = "screened"
	dropSessionEnded = "session_ended"
)

// Options configures a Bot. The zero value accepts messages from everyone, ignores the bot's own messages and imposes no rate limit.
type Options struct {
	// OwnMessages accepts messages the bot's own account sent, for example
	// typed on the paired phone.
	OwnMessages bool
	// AllowOnly limits the senders (Message.User) the bot answers. Empty
	// means everyone.
	AllowOnly []messaging.Address
	// Chats limits where the bot works: to a chat, to every chat of a community,
	// or to the direct chat with a user. It ignores messages and joins anywhere
	// else. Empty means everywhere.
	Chats []messaging.Address
	// Limiter limits requests per user. Nil disables the limit.
	Limiter *ratelimit.Limiter
	// Recorder receives the runtime's events. Nil logs them at debug level.
	Recorder Recorder
	// MaxInFlight caps concurrent Handle calls. A message that arrives at the
	// cap is dropped, and answered with a notice only while fewer than four
	// replies to refused messages are running. The same holds for a message
	// the Limiter refuses. DefaultMaxInFlight if not positive.
	MaxInFlight int
	// AfterFunc runs f once d has passed, unless stop is called first. Nil is
	// time.AfterFunc; a test brings its own clock.
	AfterFunc func(d time.Duration, f func()) (stop func() bool)
}

// Bot delivers the messages a Transport receives to an App.
type Bot struct {
	client  messaging.Transport
	tracker messaging.WorkTracker
	app     messaging.App
	log     *slog.Logger
	opts    Options
	rec     Recorder
	grace   time.Duration
	slots   chan struct{}
	// refusals holds one token per running reply to a refused message. A
	// refusal that finds it full is dropped without a reply.
	refusals chan struct{}
	// joins holds one token per running HandleJoin. A join that finds it full
	// waits, so none is lost.
	joins chan struct{}
	// observed holds the messages that wait for the Observer.
	observed chan messaging.Message
	// screened holds the messages that wait for the Screener. It is nil when
	// the app screens nothing.
	screened chan messaging.Message
	// questions are the Chat.Ask that wait, guarded by mu.
	questions map[asked]*question

	started atomic.Bool

	// mu guards the fields below and orders handlers.Add against Wait: once
	// stopped is set no handler starts, so Wait sees a fixed set.
	mu       sync.Mutex
	stopped  bool
	ended    *messaging.SessionEndedError
	handlers sync.WaitGroup
	// ctx is the handlers' context. It is set by Run before the client can
	// deliver events.
	ctx    context.Context //nolint:containedctx // one context for the whole run, shared by every handler.
	cancel context.CancelCauseFunc
}

// New returns a Bot that gives the messages client receives to app. Run starts
// it.
func New(client messaging.Transport, app messaging.App, log *slog.Logger, opts Options) *Bot {
	if log == nil {
		log = slog.Default()
	}

	rec := opts.Recorder
	if rec == nil {
		rec = logRecorder{log: log}
	}

	if opts.MaxInFlight <= 0 {
		opts.MaxInFlight = DefaultMaxInFlight
	}

	if opts.AfterFunc == nil {
		opts.AfterFunc = func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
	}

	var tracker messaging.WorkTracker
	if candidate, ok := client.(messaging.WorkTracker); ok {
		tracker = candidate
	}

	return &Bot{
		client:  client,
		tracker: tracker,
		app:     app,
		log:     log,
		opts:    opts,
		rec:     rec,
		grace:   shutdownGrace,
		slots:   make(chan struct{}, opts.MaxInFlight),

		refusals: make(chan struct{}, refusalSlots),
		joins:    make(chan struct{}, joinSlots),
		observed: make(chan messaging.Message, observeQueue),

		questions: make(map[asked]*question),
	}
}

// Run connects and hands accepted messages to the app until ctx is done or
// the session ends. It returns ctx.Err() in the first case. In the second it
// returns the *SessionEndedError, after cancelling every in-flight handler
// with that error as the cause and giving them a grace period to return. A
// session end that happened before Run returned wins over a cancelled ctx. It
// returns Connect's error if the connection cannot start, which is a
// *SessionEndedError with Reason NotPaired when the client is not paired.
//
// A Bot runs once.
func (b *Bot) Run(ctx context.Context) error {
	if !b.started.CompareAndSwap(false, true) {
		return ErrRunTwice
	}

	// One context covers the dial, the run and every handler. It ends when the
	// caller cancels ctx or a session end cancels it with the error as cause.
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(context.Canceled)

	b.ctx, b.cancel = runCtx, cancel

	b.offerCommands()
	b.tellDuties()

	if observer, ok := b.app.(messaging.Observer); ok {
		b.spawn(func(ctx context.Context) { b.observeAll(ctx, observer) })
	}

	if screener, ok := b.app.(messaging.Screener); ok && screener.Screens() {
		b.screened = make(chan messaging.Message, screenQueue)
		b.spawn(func(ctx context.Context) { b.screenAll(ctx, screener) })
	}

	connectErr := b.client.Connect(runCtx, b.onEvent)
	if end, ok := errors.AsType[*messaging.SessionEndedError](connectErr); ok {
		b.end(end)
	}

	if connectErr == nil {
		<-runCtx.Done()
	}

	b.stop()
	b.waitForHandlers()

	if connectErr == nil {
		b.client.Disconnect()
	}

	return b.result(ctx, connectErr)
}

// result is the one place Run's return value is decided, whichever way it
// ended:
//
//  1. A recorded session end is reported once and returned, even when ctx was
//     cancelled as well.
//  2. Otherwise a cancelled ctx returns its error.
//  3. Otherwise Connect's error is what ended Run.
func (b *Bot) result(ctx context.Context, connectErr error) error {
	end := b.sessionEnd()
	if end != nil {
		b.reportSessionEnd(ctx, end)

		return end
	}

	if ctx.Err() != nil {
		return ctx.Err() //nolint:wrapcheck // Run's contract is to return the context's error itself.
	}

	if connectErr != nil {
		return fmt.Errorf("connect: %w", connectErr)
	}

	return nil
}

func (b *Bot) onEvent(evt messaging.Event) {
	switch evt := evt.(type) {
	case messaging.MessageReceived:
		b.onMessage(evt.Message)
	case messaging.MemberJoined:
		b.onJoin(evt)
	case messaging.Connected:
		b.log.Info("connected")
		b.rec.Record(b.ctx, "connected")
	case messaging.Disconnected:
		b.log.Warn("disconnected, waiting to reconnect")
		b.rec.Record(b.ctx, "disconnected")
	case messaging.SessionEnded:
		b.end(&messaging.SessionEndedError{Reason: evt.Reason, Detail: evt.Detail, Remedy: evt.Remedy})
	}
}

// onMessage runs on the connection's goroutine, so it only decides. Anything
// that talks to the service runs on a handler goroutine.
func (b *Bot) onMessage(msg messaging.Message) {
	b.rec.Record(b.ctx, "message_received", messageAttrs(msg)...)
	b.beginWork()

	reason := b.filter(msg)
	if msg.Edited && (reason != "" || b.screened == nil) {
		// It was answered or dropped when it was new.
		b.endWork()

		return
	}

	if reason == "" && b.screened != nil && !msg.Pressed {
		b.screen(msg)

		return
	}

	b.dispatch(msg, reason)
}

// screen leaves msg for the Screener.
func (b *Bot) screen(msg messaging.Message) {
	select {
	case b.screened <- msg:
	default:
		b.endWork()
		b.drop(msg, dropBusy)
	}
}

// screenAll runs on one goroutine, which keeps the messages in order.
func (b *Bot) screenAll(ctx context.Context, screener messaging.Screener) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-b.screened:
			switch {
			case !b.keeps(ctx, screener, msg):
				b.endWork()
				b.drop(msg, dropScreened)
			case msg.Edited:
				b.endWork()
			default:
				b.dispatch(msg, "")
			}
		}
	}
}

func (b *Bot) keeps(ctx context.Context, screener messaging.Screener, msg messaging.Message) bool {
	keep := true

	err := b.guard(ctx, func() error {
		answer, err := screener.Screen(ctx, msg, messaging.NewUnaskedChat(b.client, msg))
		if err != nil {
			return fmt.Errorf("screen: %w", err)
		}

		keep = answer

		return nil
	})
	if err != nil && ctx.Err() == nil {
		b.log.ErrorContext(ctx, "screening failed", "id", msg.ID, "chat", msg.Chat, "error", err)
	}

	return keep
}

// dispatch gives msg to what answers it, unless reason says to drop it.
func (b *Bot) dispatch(msg messaging.Message, reason string) {
	if reason == "" {
		b.observe(msg)
	}

	if reason == "" && b.answer(msg) {
		return
	}

	if reason == "" && !b.wants(msg) {
		reason = dropNotWanted
	}

	if reason != "" {
		b.endWork()
		b.drop(msg, reason)

		return
	}

	b.serve(msg)
}

// observe leaves msg for the Observer.
func (b *Bot) observe(msg messaging.Message) {
	if _, ok := b.app.(messaging.Observer); !ok {
		return
	}

	b.beginWork()

	select {
	case b.observed <- msg:
	default:
		b.endWork()
		b.rec.Record(b.ctx, "message_unobserved", messageAttrs(msg)...)
	}
}

// observeAll runs on one goroutine, which keeps the messages in order.
func (b *Bot) observeAll(ctx context.Context, observer messaging.Observer) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-b.observed:
			err := b.guard(ctx, func() error { return observer.Observe(ctx, messaging.NewOverheard(b.chat(msg))) })
			if err != nil && ctx.Err() == nil {
				b.log.ErrorContext(ctx, "observer failed", "id", msg.ID, "chat", msg.Chat, "error", err)
			}

			b.endWork()
		}
	}
}

// serve gives msg to a handler, within the limits on one user and on the bot.
func (b *Bot) serve(msg messaging.Message) {
	chat := b.chat(msg)

	if b.opts.Limiter != nil {
		result := b.opts.Limiter.Check(string(msg.User))
		if !result.Allowed {
			b.drop(msg, dropRateLimited)

			if !b.refuse(func(ctx context.Context) {
				defer b.endWork()

				b.rateLimited(ctx, chat, result)
			}) {
				b.endWork()
			}

			return
		}
	}

	select {
	case b.slots <- struct{}{}:
	default:
		b.drop(msg, dropBusy)

		if !b.refuse(func(ctx context.Context) {
			defer b.endWork()

			b.busy(ctx, chat)
		}) {
			b.endWork()
		}

		return
	}

	started := b.spawn(func(ctx context.Context) {
		current := b.taken(b.slots)
		defer current.pause()

		b.handle(context.WithValue(ctx, turnKey{}, current), chat, msg)
	})
	if !started {
		b.endWork()
		<-b.slots

		b.drop(msg, dropSessionEnded)
	}
}

// filter returns why the bot does not listen to msg, or "" when it does.
func (b *Bot) filter(msg messaging.Message) string {
	switch {
	case msg.FromMe && !b.opts.OwnMessages:
		return dropFromMe
	case !b.worksIn(msg):
		return dropChat
	case len(b.opts.AllowOnly) > 0 && !slices.Contains(b.opts.AllowOnly, msg.User):
		return dropNotAllowed
	}

	return ""
}

func (b *Bot) wants(msg messaging.Message) bool {
	selective, ok := b.app.(messaging.Selective)

	return !ok || selective.Wants(msg)
}

// worksIn reports whether Chats covers the chat of msg.
func (b *Bot) worksIn(msg messaging.Message) bool {
	if len(b.opts.Chats) == 0 || slices.Contains(b.opts.Chats, msg.Chat) {
		return true
	}

	if msg.Group {
		return slices.Contains(b.opts.Chats, msg.Community)
	}

	// The User of an own message is the bot's account, not the person the direct
	// chat is with, so listing that account must not open every direct chat.
	return !msg.FromMe && slices.Contains(b.opts.Chats, msg.User)
}

// onJoin runs on the connection's goroutine. An app without HandleJoin ignores
// joins, and the bot ignores those of a community outside Chats.
func (b *Bot) onJoin(join messaging.MemberJoined) {
	greeter, ok := b.app.(messaging.JoinHandler)
	if !ok || (len(b.opts.Chats) > 0 && !slices.Contains(b.opts.Chats, join.Community)) {
		return
	}

	b.beginWork()

	started := b.spawn(func(ctx context.Context) {
		select {
		case b.joins <- struct{}{}:
		case <-ctx.Done():
			b.endWork()

			return
		}

		current := b.taken(b.joins)
		defer current.pause()

		b.handleJoin(context.WithValue(ctx, turnKey{}, current), greeter, join)
	})
	if !started {
		b.endWork()
	}
}

func (b *Bot) handleJoin(ctx context.Context, greeter messaging.JoinHandler, join messaging.MemberJoined) {
	chat := b.chat(messaging.Message{Chat: join.Lobby, Community: join.Community, User: join.User, Group: true})

	err := b.guard(ctx, func() error {
		return greeter.HandleJoin(ctx, join, chat)
	})

	attrs := []slog.Attr{slog.String("community", string(join.Community)), slog.String("user", string(join.User))}
	if err != nil {
		attrs = append(attrs, slog.Any("error", err))

		if !errors.As(err, new(*messaging.SessionEndedError)) {
			b.log.ErrorContext(ctx, "join handler failed", "community", join.Community, "user", join.User, "error", err)
		}
	}

	b.rec.Record(ctx, "join_handled", attrs...)
}

func (b *Bot) chat(msg messaging.Message) *messaging.Chat {
	return messaging.NewChat(b.client, msg, messaging.Runtime{
		Ended: b.sessionEnd,
		Go:    b.background,
		Ask: func(ctx context.Context, send func() error, wait time.Duration) (messaging.Message, error) {
			return b.ask(ctx, msg, send, wait)
		},
	})
}

// background is Chat.Go. A WorkTracker does not count this work: it ends on its
// own terms, not when a message is dealt with.
func (b *Bot) background(name string, work func(ctx context.Context) error) error {
	started := b.spawn(func(ctx context.Context) {
		err := b.guard(ctx, func() error { return work(ctx) })
		if err != nil && ctx.Err() == nil {
			b.log.ErrorContext(ctx, "background work failed", "work", name, "error", err)
		}
	})
	if !started {
		return messaging.ErrStopping
	}

	return nil
}

func (b *Bot) drop(msg messaging.Message, reason string) {
	b.rec.Record(b.ctx, "message_dropped", append(messageAttrs(msg), slog.String("reason", reason))...)
}

// spawn runs work on its own goroutine unless the runtime has stopped, in which
// case it reports false.
func (b *Bot) spawn(work func(ctx context.Context)) bool {
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()

		return false
	}

	b.handlers.Add(1)
	b.mu.Unlock()

	go func() {
		defer b.handlers.Done()

		work(b.ctx)
	}()

	return true
}

// refuse runs a reply to a refused message on its own goroutine. Refusals have
// their own bound, apart from slots, so they cannot take a place from real
// work. The bound limits concurrent refusal replies, not total traffic. A
// completed reply returns its token. When the bound is full, or the runtime has
// stopped, there is no reply.
func (b *Bot) refuse(reply func(ctx context.Context)) bool {
	select {
	case b.refusals <- struct{}{}:
	default:
		return false
	}

	started := b.spawn(func(ctx context.Context) {
		defer func() { <-b.refusals }()

		reply(ctx)
	})
	if !started {
		<-b.refusals
	}

	return started
}

func (b *Bot) beginWork() {
	if b.tracker != nil {
		b.tracker.BeginWork()
	}
}

func (b *Bot) endWork() {
	if b.tracker != nil {
		b.tracker.EndWork()
	}
}

func (b *Bot) handle(ctx context.Context, chat *messaging.Chat, msg messaging.Message) {
	start := time.Now()
	err := b.guard(ctx, func() error {
		return b.app.Handle(ctx, msg, chat)
	})

	attrs := append(messageAttrs(msg), slog.Duration("duration", time.Since(start)))
	if err != nil {
		attrs = append(attrs, slog.Any("error", err))

		if !errors.As(err, new(*messaging.SessionEndedError)) {
			b.log.ErrorContext(ctx, "message handler failed", "id", msg.ID, "user", msg.User, "error", err)
		}
	}

	b.rec.Record(ctx, "message_handled", attrs...)
}

// guard turns a panic in the app into an error, so one bad event does not take
// the bot down.
func (b *Bot) guard(ctx context.Context, call func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			b.log.ErrorContext(ctx, "handler panicked", "panic", r, "stack", string(debug.Stack()))

			err = fmt.Errorf("%w: %v", ErrHandlerPanic, r)
		}
	}()

	return call()
}

func (b *Bot) rateLimited(ctx context.Context, chat *messaging.Chat, result ratelimit.Result) {
	b.notify(ctx, chat.React(ctx, rateLimitReaction), "react to rate-limited message")

	if result.Notify {
		seconds := int(math.Ceil(result.ResetAfter.Seconds()))
		text := fmt.Sprintf("Too many requests. Please wait %d seconds.", seconds)

		b.notify(ctx, chat.Send(ctx, text), "send rate-limit notice")
	}
}

func (b *Bot) busy(ctx context.Context, chat *messaging.Chat) {
	b.notify(ctx, chat.React(ctx, rateLimitReaction), "react to message over the concurrency cap")
	b.notify(ctx, chat.Send(ctx, busyNotice), "send concurrency notice")
}

// notify logs a failed reply. A session that has ended is already reported.
func (b *Bot) notify(ctx context.Context, err error, what string) {
	if err != nil && !errors.As(err, new(*messaging.SessionEndedError)) {
		b.log.WarnContext(ctx, "failed to "+what, "error", err)
	}
}

// end stops the runtime for good. Only the first end counts.
func (b *Bot) end(end *messaging.SessionEndedError) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.ended != nil {
		return
	}

	b.ended = end
	b.stopped = true

	b.cancel(end)
}

func (b *Bot) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.stopped = true
}

func (b *Bot) sessionEnd() *messaging.SessionEndedError {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.ended
}

func (b *Bot) waitForHandlers() {
	done := make(chan struct{})

	go func() {
		b.handlers.Wait()
		close(done)
	}()

	timer := time.NewTimer(b.grace)
	defer timer.Stop()

	select {
	case <-done:
	case <-timer.C:
		b.log.Warn("handlers still running after the grace period", "grace", b.grace)
	}
}

// reportSessionEnd tells the operator why the bot stopped and what to do.
func (b *Bot) reportSessionEnd(ctx context.Context, end *messaging.SessionEndedError) {
	b.rec.Record(ctx, "session_ended",
		slog.String("reason", end.Reason.String()),
		slog.String("detail", end.Detail),
	)

	b.log.ErrorContext(ctx, "session ended",
		"reason", end.Reason.String(),
		"detail", end.Detail,
		"remedy", cmp.Or(end.Remedy, "start the bot again"),
	)
}

func messageAttrs(msg messaging.Message) []slog.Attr {
	attrs := []slog.Attr{
		slog.String("id", msg.ID),
		slog.String("chat", string(msg.Chat)),
		slog.String("user", string(msg.User)),
	}
	if msg.Community != "" {
		attrs = append(attrs, slog.String("community", string(msg.Community)))
	}

	return attrs
}
