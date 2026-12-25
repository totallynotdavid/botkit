package bot_test

import (
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/risinghq/botkit/internal/bot"
	"github.com/risinghq/botkit/messaging"
)

// reader observes messages, and wants none.
type reader struct {
	appFunc

	read chan string
}

func (reader) Wants(messaging.Message) bool { return false }

func (r reader) Observe(ctx context.Context, heard messaging.Overheard) error {
	select {
	case r.read <- heard.Text:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("observe: %w", context.Cause(ctx))
	}
}

func TestAnObserverReadsWhatTheBotAcceptsInOrder(t *testing.T) {
	t.Parallel()

	const messages = 2000

	app := reader{appFunc: count(new(atomic.Int32)), read: make(chan string)}
	env := start(t, app, bot.Options{Chats: []messaging.Address{group}})

	env.client.Deliver(messaging.Message{Sender: alice, Text: "elsewhere"})

	// Nobody reads yet, and still no delivery waits.
	for number := range messages {
		env.client.Deliver(messaging.Message{Sender: alice, Chat: group, Group: true, Text: strconv.Itoa(number)})
	}

	missed := len(env.rec.named("message_unobserved"))
	if missed == 0 || missed == messages {
		t.Fatalf("%d messages were not observed, want only those that did not fit", missed)
	}

	for number := range messages - missed {
		if got := <-app.read; got != strconv.Itoa(number) {
			t.Fatalf("observed %q, want %d", got, number)
		}
	}
}
