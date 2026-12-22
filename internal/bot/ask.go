package bot

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// asked is where a question waits for its answer: one user in one chat.
type asked struct{ chat, user messaging.Address }

// question is a Chat.Ask that waits. Whoever removes it from Bot.questions
// settles it, once: with the answer, or with nil when none came. The one who
// settles it has begun work for the asker, so a WorkTracker sees no gap before
// the asker goes on.
type question struct{ settled chan *messaging.Message }

// ask is Chat.Ask for the event msg.
func (b *Bot) ask(
	ctx context.Context, msg messaging.Message, send func() error, wait time.Duration,
) (messaging.Message, error) {
	where := asked{chat: msg.Chat, user: msg.User}
	waiting := &question{settled: make(chan *messaging.Message, 1)}

	// The question waits before it is sent, so a quick answer finds it.
	b.open(where, waiting)

	err := send()
	if err != nil {
		b.abandon(where, waiting)

		return messaging.Message{}, err
	}

	stop := b.opts.AfterFunc(wait, func() {
		if b.remove(where, waiting) {
			b.beginWork()

			waiting.settled <- nil
		}
	})
	defer stop()

	held := turnOf(ctx)
	paused := held.pause()

	select {
	case answer := <-waiting.settled:
		if !paused {
			b.endWork()
		} else if !held.resume(ctx) {
			b.endWork()

			return messaging.Message{}, context.Cause(ctx) //nolint:wrapcheck // the cause says why the bot stops.
		}

		if answer == nil {
			return messaging.Message{}, messaging.ErrNoAnswer
		}

		return *answer, nil
	case <-ctx.Done():
		b.abandon(where, waiting)

		return messaging.Message{}, context.Cause(ctx) //nolint:wrapcheck // as above.
	}
}

// open makes waiting the question of where. One that waited there gets no answer.
func (b *Bot) open(where asked, waiting *question) {
	b.mu.Lock()
	older := b.questions[where]
	b.questions[where] = waiting
	b.mu.Unlock()

	if older != nil {
		b.beginWork()

		older.settled <- nil
	}
}

// remove reports whether waiting was still open, and closes it.
func (b *Bot) remove(where asked, waiting *question) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.questions[where] != waiting {
		return false
	}

	delete(b.questions, where)

	return true
}

// abandon closes waiting for an asker that no longer needs the answer.
func (b *Bot) abandon(where asked, waiting *question) {
	if !b.remove(where, waiting) {
		<-waiting.settled
		b.endWork()
	}
}

// answer gives msg to the question that waits for it, if one does. A command is
// never an answer, so a user can still use the bot while it waits.
func (b *Bot) answer(msg messaging.Message) bool {
	commander, ok := b.app.(messaging.Commander)
	if ok && commander.IsCommand(msg) {
		return false
	}

	where := asked{chat: msg.Chat, user: msg.User}

	b.mu.Lock()
	waiting := b.questions[where]
	delete(b.questions, where)
	b.mu.Unlock()

	if waiting == nil {
		return false
	}

	waiting.settled <- &msg

	return true
}

type turnKey struct{}

// turn is what a running handler takes from the others: its slot, and the work
// a WorkTracker counts. A handler that waits for a person gives both back, so
// silent people do not keep the bot busy.
type turn struct {
	bot   *Bot
	slots chan struct{}
	held  atomic.Bool
}

// taken is the turn of a handler that has its slot and its work.
func (b *Bot) taken(slots chan struct{}) *turn {
	t := &turn{bot: b, slots: slots}
	t.held.Store(true)

	return t
}

// turnOf is the turn ctx runs in, or nil.
func turnOf(ctx context.Context) *turn {
	held, ok := ctx.Value(turnKey{}).(*turn)
	if !ok {
		return nil
	}

	return held
}

// pause gives the turn back and reports whether there was one to give. Work of
// Chat.Go has none, which is a nil turn.
func (t *turn) pause() bool {
	if t == nil || !t.held.CompareAndSwap(true, false) {
		return false
	}

	<-t.slots
	t.bot.endWork()

	return true
}

// resume takes a slot again. The caller already began the work. It reports false
// when ctx ended first.
func (t *turn) resume(ctx context.Context) bool {
	select {
	case t.slots <- struct{}{}:
		t.held.Store(true)

		return true
	case <-ctx.Done():
		return false
	}
}
