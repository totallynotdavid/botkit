package botkittest_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// ana is a member of the room.
const ana = "ana"

func botOf(modules ...module.New) botkit.Bot {
	return botkit.Bot{Name: "tested", Platforms: []messaging.Platform{discord.Platform()}, Modules: modules}
}

// newEcho answers whoever talks to the bot with what it was told, and edits its
// first answer.
func newEcho(_ context.Context, host module.Host) (module.Module, error) {
	sign := host.Env.Required("ECHO_SIGN")

	return module.Module{
		Wants: messaging.Message.ForBot,
		OnMessage: func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
			sent, err := chat.Post(ctx, "...")
			if err != nil {
				return err
			}

			text := msg.WithoutTag()
			if msg.Quoted != nil {
				text += " < " + msg.Quoted.Text
			}

			_, err = chat.Edit(ctx, sent, text+sign)

			return err
		},
	}, nil
}

func TestMembersTagTheBotAndReplyToMessages(t *testing.T) {
	t.Parallel()

	room := botkittest.NewGroup(t, botOf(newEcho), botkittest.Setting("ECHO_SIGN", "!"))

	if got := room.Write(ana, "hello"); len(got.Messages) != 0 {
		t.Errorf("a message for nobody was answered with %+v", got)
	}

	tagged := room.Write(ana, botkittest.Tag+" hello")
	if tagged.Text() != "hello!" {
		t.Fatalf("a tag was answered with %q, want %q", tagged.Text(), "hello!")
	}

	followed := room.Reply("luis", tagged.Messages[0], "again")
	if followed.Text() != "again < hello!!" {
		t.Errorf("a reply to the bot was answered with %q", followed.Text())
	}

	question := botkittest.Message{From: ana, Text: "anyone?"}
	if got := room.Reply("luis", question, "me"); len(got.Messages) != 0 {
		t.Errorf("a reply to ana was answered with %+v", got)
	}

	if got := room.Reply("luis", question, botkittest.Tag+" help"); got.Text() != "help < anyone?!" {
		t.Errorf("a tag in a reply to ana was answered with %q", got.Text())
	}
}

func TestMembersSendPicturesAndReplyToThem(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botOf(func(context.Context, module.Host) (module.Module, error) {
		return module.Module{
			Wants: messaging.Message.ForBot,
			OnMessage: func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
				media := msg.Media
				if media == nil {
					media = msg.QuotedMedia()
				}

				data, err := chat.Download(ctx, media)
				if err != nil {
					return err
				}

				return chat.Send(ctx, media.MIME+" "+string(data)+" "+msg.WithoutTag())
			},
		}, nil
	}))
	cat := messaging.Image{Data: []byte("cat"), MIME: "image/png", Caption: botkittest.Tag + " look"}

	if got := room.WriteImage(ana, cat).Text(); got != "image/png cat look" {
		t.Errorf("a picture was answered with %q", got)
	}

	sent := botkittest.Message{From: ana, Image: &cat}
	if got := room.Reply("luis", sent, botkittest.Tag+" what?").Text(); got != "image/png cat what?" {
		t.Errorf("a reply to a picture was answered with %q", got)
	}
}

func TestAdvanceRunsEachJobAtItsTurn(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, time.March, 5, 23, 0, 0, 0, time.UTC)
	told := func(name string, every time.Duration) module.Job {
		return module.Job{
			Name: name, Every: every,
			Run: func(ctx context.Context, transport messaging.Transport, now time.Time) error {
				_, err := transport.SendText(ctx, "general", name+" "+now.Format("Mon 15:04"))

				return err
			},
		}
	}
	room := botkittest.NewServer(t, botOf(func(context.Context, module.Host) (module.Module, error) {
		return module.Module{Jobs: []module.Job{told("slow", 90*time.Minute), told("quick", time.Hour)}}, nil
	}), botkittest.StartingAt(start))

	if got := room.Advance(59 * time.Minute); len(got.Messages) != 0 {
		t.Errorf("before any turn the jobs sent %q", got.Text())
	}

	want := []string{"quick Sat 00:00", "slow Sat 00:30", "quick Sat 01:00"}
	if got := room.Advance(time.Hour + time.Minute); got.Text() != strings.Join(want, "\n") {
		t.Errorf("the jobs sent %q, want %q", got.Text(), want)
	}

	if got := room.Now(); !got.Equal(start.Add(2 * time.Hour)) {
		t.Errorf("the clock says %s, want two hours after the start", got)
	}

	if got, want := room.SkipAhead(5*time.Hour).Text(), "slow Sat 06:00\nquick Sat 06:00"; got != want {
		t.Errorf("after five hours at once the jobs sent %q, want %q", got, want)
	}
}

// newOrder is a command that asks what to bring.
func newOrder(context.Context, module.Host) (module.Module, error) {
	return module.Module{Commands: []module.Command{{
		Name: "order", Description: "Order a drink",
		Run: func(ctx context.Context, req module.Request) error {
			drink, err := req.Chat.Ask(ctx, "What do you drink?", time.Minute)
			if errors.Is(err, messaging.ErrNoAnswer) {
				return messaging.Refuse("The bar has closed.")
			}

			if err != nil {
				return err
			}

			return req.Reply(ctx, "One %s.", drink.Text)
		},
	}}}, nil
}

func TestACommandAsksItsUser(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botOf(newOrder))
	expect := func(what string, got botkittest.Answer, want string) {
		t.Helper()

		if got.Text() != want {
			t.Errorf("%s was answered with %q, want %q", what, got.Text(), want)
		}
	}

	expect("the command", room.Write(ana, "!order"), "What do you drink?")
	expect("a message of somebody else", room.Write("luis", "tea"), "")
	expect("a command meanwhile", room.Write(ana, "!help order"), room.Write("luis", "!help order").Text())
	expect("the answer", room.Write(ana, "coffee"), "One coffee.")
	expect("a message after the answer", room.Write(ana, "coffee"), "")

	room.Write(ana, "!order")
	expect("59 seconds of silence", room.Advance(59*time.Second), "")
	expect("a minute of silence", room.Advance(time.Second), "The bar has closed.")
	expect("a late answer", room.Write(ana, "coffee"), "")
}
