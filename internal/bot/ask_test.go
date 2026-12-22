//nolint:wrapcheck // The apps here hand on the error the runtime gave them.
package bot_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/bot"
	"github.com/risinghq/botkit/messaging"
)

const question = "Which one?"

// asks whoever writes "ask", and repeats any other message.
func asks(ctx context.Context, m messaging.Message, chat *messaging.Chat) error {
	if m.Text != "ask" {
		return chat.Send(ctx, "heard "+m.Text)
	}

	answer, err := chat.Ask(ctx, question, time.Hour)
	if errors.Is(err, messaging.ErrNoAnswer) {
		return chat.Send(ctx, "gave up")
	}

	if err != nil {
		return err
	}

	return chat.Send(ctx, "chose "+answer.Text)
}

func TestAskLeavesTheBotToOthersWhileItWaits(t *testing.T) {
	t.Parallel()

	env := start(t, appFunc(asks), bot.Options{MaxInFlight: 1})
	says := func(message messaging.Message, want string) {
		t.Helper()
		env.client.Deliver(message)

		err := env.client.WaitForWork(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		sent := env.client.Sent()
		if len(sent) == 0 || sent[len(sent)-1].Text != want {
			t.Fatalf("%q was followed by %+v, want %q last", message.Text, sent, want)
		}
	}

	says(direct(alice, "ask"), question)
	says(direct(bob, "ask"), question)
	says(direct(bob, "blue"), "chose blue")
	says(direct(bob, "hello"), "heard hello")
	says(direct(alice, "red"), "chose red")
	says(direct(alice, "hello"), "heard hello")
}

func TestNewerQuestionReplacesTheOneThatWaits(t *testing.T) {
	t.Parallel()

	older, next := make(chan error, 1), make(chan struct{})
	env := start(t, appFunc(func(ctx context.Context, _ messaging.Message, chat *messaging.Chat) error {
		err := chat.Go("older", func(ctx context.Context) error {
			_, err := chat.Ask(ctx, "older", time.Hour)
			older <- err

			return nil
		})
		if err != nil {
			return err
		}

		<-next

		answer, err := chat.Ask(ctx, "newer", time.Hour)
		if err != nil {
			return err
		}

		return chat.Send(ctx, "newer got "+answer.Text)
	}), bot.Options{})

	env.client.Deliver(direct(alice, "ask"))
	eventually(t, "the older question", func() bool { return len(env.client.Sent()) == 1 })
	close(next)
	eventually(t, "the newer question", func() bool { return len(env.client.Sent()) == 2 })

	err := <-older
	if !errors.Is(err, messaging.ErrNoAnswer) {
		t.Errorf("the older question ended with %v, want ErrNoAnswer", err)
	}

	env.client.Deliver(direct(alice, "blue"))
	eventually(t, "the answer", func() bool { return len(env.client.Sent()) == 3 })

	if got := env.client.Sent()[2].Text; got != "newer got blue" {
		t.Errorf("the answer led to %q", got)
	}
}

func TestStoppingEndsAQuestion(t *testing.T) {
	t.Parallel()

	ended := make(chan error, 1)
	env := start(t, appFunc(func(ctx context.Context, _ messaging.Message, chat *messaging.Chat) error {
		_, err := chat.Ask(ctx, question, time.Hour)
		ended <- err

		return err
	}), bot.Options{})

	env.client.Deliver(direct(alice, "ask"))
	eventually(t, "the question", func() bool { return len(env.client.Sent()) == 1 })
	env.stop()
	env.wait(t)

	err := <-ended
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the question ended with %v, want the end of the bot", err)
	}
}
