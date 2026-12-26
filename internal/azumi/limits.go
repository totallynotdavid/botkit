package azumi

import (
	"context"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const (
	callAnswer = "answer"
	callNotice = "notice"

	// keepCalls is no shorter than the longest window of a limit.
	keepCalls = time.Hour
)

// limits keep one person from taking all of the bot. They count across chats, and
// over the last minute rather than by the clock.
type limits struct {
	store      limitsStore
	supporters supportersStore
	// perMinute is for those without a quota of their own, and forSupporters for the
	// supporters among them.
	perMinute, forSupporters int
}

// refused is a question over the limit.
type refused struct {
	limit int
	wait  time.Duration
	// isFirst is set for the first in a minute, the only one that gets an answer.
	isFirst bool
}

func (r refused) String() string {
	seconds := max(int((r.wait+time.Second-1)/time.Second), 1)

	return fmt.Sprintf("That is over your limit of %s a minute. Try again in %s.",
		counted(r.limit, "message"), counted(seconds, "second"))
}

func counted(count int, what string) string {
	if count == 1 {
		return "1 " + what
	}

	return fmt.Sprintf("%d %ss", count, what)
}

// ask counts a question of person, or returns why it is over the limit.
func (l limits) ask(ctx context.Context, person messaging.Address, now time.Time) (*refused, error) {
	limit, err := l.of(ctx, person)
	if err != nil {
		return nil, err
	}

	wait, err := l.spend(ctx, person, callAnswer, now, limit, time.Minute)
	if err != nil || wait == 0 {
		return nil, err
	}

	told, err := l.spend(ctx, person, callNotice, now, 1, time.Minute)
	if err != nil {
		return nil, err
	}

	return &refused{limit: limit, wait: wait, isFirst: told == 0}, nil
}

// of is how many questions a minute person may ask.
func (l limits) of(ctx context.Context, person messaging.Address) (int, error) {
	own, hasOwn, err := l.store.quotaOf(ctx, person)
	if err != nil {
		return 0, err
	}

	if hasOwn {
		return own.perMinute, nil
	}

	supporter, err := l.supporters.find(ctx, person)

	return l.usual(supporter != 0), err
}

// usual is the limit of someone without a quota.
func (l limits) usual(isSupporter bool) int {
	if isSupporter {
		return l.forSupporters
	}

	return l.perMinute
}

// spend counts a call and returns 0, or how long until person may make the next one
// when limit of them are in the window that ends now.
func (l limits) spend(
	ctx context.Context, person messaging.Address, kind string, now time.Time, limit int, window time.Duration,
) (time.Duration, error) {
	since := now.Add(-window)

	isCounted, err := l.store.spend(ctx, person, kind, now, since, limit)
	if err != nil || isCounted {
		return 0, err
	}

	// The next call fits once this one leaves the window.
	blocking, err := l.store.lastButOf(ctx, person, kind, since, limit-1)
	if err != nil {
		return 0, err
	}

	return max(blocking.Add(window).Sub(now), time.Millisecond), nil
}

func (l limits) prune(ctx context.Context, _ messaging.Transport, now time.Time) error {
	return l.store.deleteBefore(ctx, now.Add(-keepCalls))
}
