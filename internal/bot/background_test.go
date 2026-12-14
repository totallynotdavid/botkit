package bot_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/messaging"
)

var errCallLost = errors.New("the call was lost")

func TestBackgroundWorkOutlastsTheAnswerAndTakesNoSlot(t *testing.T) {
	t.Parallel()

	finish := make(chan struct{})

	env := start(t, appFunc(func(ctx context.Context, m messaging.Message, chat *messaging.Chat) error {
		if m.Text != "stay" {
			return chat.Send(ctx, "answered")
		}

		return chat.Go("stay", func(ctx context.Context) error {
			<-finish

			return chat.Send(ctx, "stayed")
		})
	}), bot.Options{MaxInFlight: 1})

	env.client.Deliver(direct(alice, "stay"))
	eventually(t, "the first answer", func() bool { return len(env.rec.named("message_handled")) == 1 })
	env.client.Deliver(direct(alice, "hello"))
	eventually(t, "the second answer", func() bool { return len(env.client.Sent()) == 1 })
	close(finish)
	eventually(t, "the work", func() bool { return len(env.client.Sent()) == 2 })

	if sent := env.client.Sent(); sent[0].Text != "answered" || sent[1].Text != "stayed" {
		t.Errorf("sent %q and then %q", sent[0].Text, sent[1].Text)
	}
}

func TestStoppingWaitsForBackgroundWork(t *testing.T) {
	t.Parallel()

	env := start(t, appFunc(func(_ context.Context, _ messaging.Message, chat *messaging.Chat) error {
		return chat.Go("stay", func(ctx context.Context) error {
			<-ctx.Done()

			return chat.Send(context.WithoutCancel(ctx), "goodbye")
		})
	}), bot.Options{})

	env.client.Deliver(direct(alice, "stay"))
	eventually(t, "the answer", func() bool { return len(env.rec.named("message_handled")) == 1 })
	env.stop()
	env.wait(t)

	if sent := env.client.Sent(); len(sent) != 1 || sent[0].Text != "goodbye" {
		t.Errorf("sent %v, want the work's goodbye", sent)
	}
}

func TestFailedBackgroundWorkIsLoggedAndTheBotGoesOn(t *testing.T) {
	t.Parallel()

	for name, work := range map[string]func(context.Context) error{
		"an error": func(context.Context) error { return errCallLost },
		"a panic":  func(context.Context) error { panic(errCallLost) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			env := start(t, appFunc(func(ctx context.Context, m messaging.Message, chat *messaging.Chat) error {
				if m.Text != "stay" {
					return chat.Send(ctx, "answered")
				}

				return chat.Go("stay in a call", work)
			}), bot.Options{})

			env.client.Deliver(direct(alice, "stay"))
			eventually(t, "a log line naming the work", func() bool {
				return slices.ContainsFunc(env.logs.at(slog.LevelError), func(r slog.Record) bool {
					return attr(r, "work") == "stay in a call"
				})
			})

			env.client.Deliver(direct(alice, "hello"))
			eventually(t, "an answer", func() bool { return len(env.client.Sent()) == 1 })
		})
	}
}
