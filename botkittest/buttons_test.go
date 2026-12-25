package botkittest_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// newPanel posts buttons that run its other commands.
func newPanel(context.Context, module.Host) (module.Module, error) {
	return module.Module{Commands: []module.Command{
		{
			Name: "panel", Description: "Show the buttons", Usage: "panel",
			Run: func(ctx context.Context, req module.Request) error {
				return req.Chat.SendButtons(ctx, "Pick one.",
					messaging.Button{Label: "Greet", Command: req.Prefix + "greet"},
					messaging.Button{Label: "Purge", Command: req.Prefix + "purge"},
				)
			},
		},
		{
			Name: "greet", Description: "Say hello", Usage: "greet",
			Run: func(ctx context.Context, req module.Request) error {
				return req.Chat.Send(ctx, "Hello, "+req.Message.PushName+".")
			},
		},
		{
			Name: "purge", Description: "For those in charge", Usage: "purge",
			Run: func(ctx context.Context, req module.Request) error {
				err := req.Authorize(ctx, messaging.DeleteMessages, "")
				if err != nil {
					return err
				}

				return req.Chat.Send(ctx, "Purged.")
			},
		},
		{
			Name: "twins", Description: "Two buttons for one command", Usage: "twins",
			Run: func(ctx context.Context, req module.Request) error {
				twin := messaging.Button{Label: "Greet", Command: req.Prefix + "greet"}

				err := req.Chat.SendButtons(ctx, "Pick one.", twin, twin)
				if errors.Is(err, messaging.ErrButtons) {
					return messaging.Refuse("Refused.")
				}

				return err
			},
		},
	}}, nil
}

func TestAButtonRunsItsCommandAsWhoPressedIt(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botOf(newPanel))

	panel := room.Write("owner", "!panel").Messages[0]

	if got := room.Tap("luis", panel, "Greet"); got.Text() != "Hello, luis." {
		t.Errorf("luis pressed Greet and got %q", got.Text())
	}

	// The owner posted the panel, which gives ana none of the owner's rights.
	if got := room.Tap(ana, panel, "Purge"); got.Reaction != "🚫" || strings.Contains(got.Text(), "Purged") {
		t.Errorf("ana pressed Purge and got %+v", got)
	}

	if got := room.Tap("owner", panel, "Purge"); got.Text() != "Purged." {
		t.Errorf("owner pressed Purge and got %q", got.Text())
	}

	if got := room.Write(ana, "!twins"); got.Text() != "Refused." {
		t.Errorf("two buttons for one command got %+v", got)
	}
}

func TestAGroupWithoutButtonsNamesTheCommands(t *testing.T) {
	t.Parallel()

	room := botkittest.NewGroup(t, botOf(newPanel))

	got := room.Write(ana, "!panel")
	if want := "Pick one.\n\nGreet: !greet\nPurge: !purge"; got.Text() != want {
		t.Errorf("panel = %q, want %q", got.Text(), want)
	}

	if buttons := got.Messages[0].Buttons; !slices.Equal(buttons, nil) {
		t.Errorf("buttons = %+v, want none in a group", buttons)
	}
}

// newMute lets nothing that luis writes through.
func newMute(context.Context, module.Host) (module.Module, error) {
	return module.Module{
		Screen: func(_ context.Context, msg messaging.Message, _ *messaging.Chat) (bool, error) {
			return msg.PushName != "luis", nil
		},
	}, nil
}

func TestAPressIsNotScreened(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botOf(newPanel, newMute))

	panel := room.Write("owner", "!panel").Messages[0]

	if got := room.Write("luis", "!greet"); got.Text() != "" {
		t.Fatalf("luis wrote !greet and got %q", got.Text())
	}

	if got := room.Tap("luis", panel, "Greet"); got.Text() != "Hello, luis." {
		t.Errorf("luis pressed Greet and got %q", got.Text())
	}
}
