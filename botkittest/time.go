package botkittest

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

// clock is the time in the room. It stands still between two calls of Advance.
type clock struct {
	mu  sync.Mutex
	now time.Time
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

// jobs are those of the bot. The bot hands them over before it connects, and
// the room uses them only after that.
type jobs struct {
	ctx       context.Context //nolint:containedctx // the bot ends it when it stops.
	transport messaging.Transport
	turns     []turn
}

// turn is the next run of a job.
type turn struct {
	job module.Job
	at  time.Time
}

// take returns what the bot starts its jobs with.
func (j *jobs) take(start time.Time) func(context.Context, messaging.Transport, []module.Job, *slog.Logger) func() {
	return func(ctx context.Context, transport messaging.Transport, all []module.Job, _ *slog.Logger) func() {
		j.ctx, j.transport = ctx, transport

		for _, job := range all {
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

// Now is the time in the room, which dates the messages of the members.
func (r *Room) Now() time.Time { return r.clock.read() }

// Advance moves the clock of the room by d and runs every job that comes due on
// the way, in order, each at its own time. The Answer is what they sent. A job
// that returns an error fails the test.
//
// Only what the bot gets as an argument follows this clock: the time of a
// message and the now of a job. A module that calls time.Now reads the clock of
// the machine.
func (r *Room) Advance(d time.Duration) Answer {
	r.t.Helper()

	end := r.Now().Add(d)

	return r.answer(func() {
		for due := r.jobs.next(end); due != nil; due = r.jobs.next(end) {
			r.clock.set(due.at)

			err := due.job.Run(r.jobs.ctx, r.jobs.transport, due.at)
			if err != nil {
				r.t.Errorf("botkittest: job %s at %s: %v", due.job.Name, due.at, err)
			}

			due.at = due.at.Add(due.job.Every)
		}

		r.clock.set(end)
	})
}
