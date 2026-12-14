package events

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	// notice is how long before an event its reminder goes out.
	notice = time.Hour
	// lateness is how long after the start a reminder is still worth sending, when
	// the bot was down or the service refused it.
	lateness = 15 * time.Minute
	// maxMentions keeps a reminder within the length of a message on every service.
	maxMentions = 40
)

// reminder is when the people who go to an event that starts at start hear of it
// again. An event planned at shorter notice has its reminder at the start.
func reminder(start, now time.Time) time.Time {
	before := start.Add(-notice)
	if before.After(now) {
		return before
	}

	return start
}

// remindDue reminds the people of the events that are about to start, and
// forgets those that have started.
func (e *events) remindDue(ctx context.Context, transport messaging.Transport, now time.Time) error {
	err := e.store.forget(ctx, now.Add(-lateness))
	if err != nil {
		return err
	}

	due, err := e.store.due(ctx, now)
	if err != nil {
		return err
	}

	failures := make([]error, 0, len(due))
	for i := range due {
		failures = append(failures, e.remind(ctx, transport, &due[i], now))
	}

	return errors.Join(failures...)
}

// remind writes to each person in the chat where they last answered.
func (e *events) remind(ctx context.Context, transport messaging.Transport, due *event, now time.Time) error {
	answers, err := e.byPerson(ctx, due.id)
	if err != nil {
		return err
	}

	var chats []messaging.Address

	waiting := map[messaging.Address][]answer{}

	for i := range answers {
		given := answers[i]
		if !given.going || given.reminded {
			continue
		}

		if len(waiting[given.chat]) == 0 {
			chats = append(chats, given.chat)
		}

		waiting[given.chat] = append(waiting[given.chat], given)
	}

	var failures []error

	for _, chat := range chats {
		for group := range slices.Chunk(waiting[chat], maxMentions) {
			failures = append(failures, e.tell(ctx, transport, chat, due.soon(now), group))
		}
	}

	return errors.Join(failures...)
}

// tell marks the answers before it writes, so a crash loses a reminder and never
// repeats it. A failed one is tried again on the next call.
func (e *events) tell(
	ctx context.Context, transport messaging.Transport, chat messaging.Address, text string, group []answer,
) error {
	var (
		claimed  []answer
		mentions []string
	)

	for _, given := range group {
		marked, err := e.store.markReminded(ctx, given.id, true)
		if err != nil {
			return errors.Join(err, e.release(ctx, claimed))
		}

		if marked {
			claimed = append(claimed, given)
			mentions = append(mentions, given.mention)
		}
	}

	if len(claimed) == 0 {
		return nil
	}

	err := transport.SendText(ctx, chat, text+"\n"+strings.Join(mentions, " "))
	if err != nil {
		return errors.Join(fmt.Errorf("remind %s: %w", chat, err), e.release(ctx, claimed))
	}

	return nil
}

// release lets the next call remind the people of claimed, also when the bot is
// stopping.
func (e *events) release(ctx context.Context, claimed []answer) error {
	ctx = context.WithoutCancel(ctx)
	failures := make([]error, 0, len(claimed))

	for i := range claimed {
		_, err := e.store.markReminded(ctx, claimed[i].id, false)
		failures = append(failures, err)
	}

	return errors.Join(failures...)
}

// soon says how long is left, because the reader can be in another timezone.
func (e *event) soon(now time.Time) string {
	left, title := int(e.start.Sub(now).Round(time.Minute).Minutes()), module.Preview(e.title)

	switch {
	case left > 1:
		return fmt.Sprintf("%s starts in %d minutes, on %s.", title, left, e.when())
	case left == 1:
		return title + " starts in a minute."
	default:
		return title + " starts now."
	}
}
