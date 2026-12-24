package botkittest

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// clock is the time in the room. It stands still between two calls of Advance.
type clock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*timer
}

// timer is a question of the bot that waits for its answer.
type timer struct {
	at   time.Time
	fire func()
}

// afterFunc is the time.AfterFunc of the room.
func (c *clock) afterFunc(d time.Duration, f func()) (stop func() bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	added := &timer{at: c.now.Add(d), fire: f}
	c.timers = append(c.timers, added)

	return func() bool { return c.remove(added) }
}

func (c *clock) remove(old *timer) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	at := slices.Index(c.timers, old)
	if at < 0 {
		return false
	}

	c.timers = slices.Delete(c.timers, at, at+1)

	return true
}

// next is the timer that ends first and no later than end, or nil.
func (c *clock) next(end time.Time) *timer {
	c.mu.Lock()
	defer c.mu.Unlock()

	var first *timer

	for _, candidate := range c.timers {
		if !candidate.at.After(end) && (first == nil || candidate.at.Before(first.at)) {
			first = candidate
		}
	}

	return first
}

func (c *clock) read() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *clock) set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = now
}

// jobs are those of the bot, with its pages. The bot hands them over before it
// connects, and the room uses them only after that.
type jobs struct {
	ctx       context.Context //nolint:containedctx // the bot ends it when it stops.
	transport messaging.Transport
	turns     []turn
	built     module.Built
}

// turn is the next run of a job.
type turn struct {
	job module.Job
	at  time.Time
}

// take returns what the bot starts its jobs with.
func (j *jobs) take(start time.Time) func(context.Context, messaging.Transport, module.Built, *slog.Logger) func() {
	return func(ctx context.Context, transport messaging.Transport, built module.Built, _ *slog.Logger) func() {
		j.ctx, j.transport, j.built = ctx, transport, built

		for _, job := range built.Jobs {
			j.turns = append(j.turns, turn{job: job, at: start.Add(job.Every)})
		}

		return func() {}
	}
}

// next is the job whose turn comes first and no later than end, or nil.
func (j *jobs) next(end time.Time) *turn {
	var first *turn

	for i := range j.turns {
		candidate := &j.turns[i]
		if !candidate.at.After(end) && (first == nil || candidate.at.Before(first.at)) {
			first = candidate
		}
	}

	return first
}

// postpone moves the turns before end to end.
func (j *jobs) postpone(end time.Time) {
	for i := range j.turns {
		if j.turns[i].at.Before(end) {
			j.turns[i].at = end
		}
	}
}

// Now is the time in the room, which dates the messages of the members.
func (r *Room) Now() time.Time { return r.clock.read() }

// Advance moves the clock of the room by d and runs every job that comes due on
// the way, in order, each at its own time. A Chat.Ask whose wait is over on the
// way gets no answer. The Answer is what the bot sent meanwhile. A job that
// returns an error fails the test.
//
// Only what the bot gets as an argument follows this clock: the time of a
// message and the now of a job. A module that calls time.Now reads the clock of
// the machine.
func (r *Room) Advance(d time.Duration) Answer {
	r.t.Helper()

	end := r.Now().Add(d)

	return r.answer(func() {
		for r.step(end) {
		}

		r.clock.set(end)
	})
}

// SkipAhead moves the clock by d as if the bot had been busy or off until then:
// each job that came due runs once, at the end. It takes no longer for a month
// than for a minute, which Advance does when a job runs often.
func (r *Room) SkipAhead(d time.Duration) Answer {
	r.t.Helper()

	r.jobs.postpone(r.Now().Add(d))

	return r.Advance(d)
}

// step runs what comes first, a question that ends or a job, and reports false
// when nothing is due by end.
func (r *Room) step(end time.Time) bool {
	r.t.Helper()

	due, question := r.jobs.next(end), r.clock.next(end)

	switch {
	case question != nil && (due == nil || !due.at.Before(question.at)):
		r.clock.set(question.at)

		if r.clock.remove(question) {
			question.fire()
		}

		// The bot may ask again or change what a later job reads.
		err := r.server.WaitForWork(r.ctx)
		if err != nil {
			r.t.Fatalf("botkittest: wait for the bot: %v", err)
		}
	case due != nil:
		r.clock.set(due.at)

		err := due.job.Run(r.jobs.ctx, r.jobs.transport, due.at)
		if err != nil {
			r.t.Errorf("botkittest: job %s at %s: %v", due.job.Name, due.at, err)
		}

		due.at = due.at.Add(due.job.Every)
	default:
		return false
	}

	return true
}
