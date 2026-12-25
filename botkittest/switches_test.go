package botkittest_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	garden = "garden"
	pond   = "pond"
	water  = "water"
)

// newGarden is a module that uses everything a switch turns off, with a part.
func newGarden(context.Context, module.Host) (module.Module, error) {
	tell := func(text string) func(context.Context, messaging.Transport, time.Time) error {
		return func(ctx context.Context, transport messaging.Transport, _ time.Time) error {
			_, err := transport.SendText(ctx, "general", text)

			return err
		}
	}

	return module.Module{
		Name: garden, About: "Grows things.",
		Commands: []module.Command{{
			Name: water, Description: "Water the plants", Usage: water,
			Run: func(ctx context.Context, req module.Request) error { return req.Reply(ctx, "Watered.") },
		}},
		OnMessage: func(ctx context.Context, _ messaging.Message, chat *messaging.Chat) error {
			return chat.Send(ctx, "The garden hears you.")
		},
		OnJoin: func(ctx context.Context, _ messaging.MemberJoined, chat *messaging.Chat) error {
			return chat.Send(ctx, "Welcome to the garden.")
		},
		Jobs: []module.Job{
			{Name: "grow", Every: time.Hour, Run: tell("A flower opened.")},
			{Name: "rake", Every: time.Hour, Always: true, Run: tell("Raked.")},
		},
		Parts: []module.Module{{
			Name: pond, About: "Has fish.",
			Tools: []module.Tool{{
				Name: "feed", Description: "Feed the fish.", Place: module.InBoth,
				Run: module.Takes(func(context.Context, module.Request, struct{}) (string, error) { return "Fed.", nil }),
			}},
		}},
	}, nil
}

func TestTheOperatorSwitchesAModuleOff(t *testing.T) {
	t.Parallel()

	var switches *module.Switches

	keep := func(_ context.Context, host module.Host) (module.Module, error) {
		switches = host.Switches

		return module.Module{}, nil
	}
	room := botkittest.NewServer(t, botOf(keep, newGarden, botkittest.Puppet))

	turn := func(name string, on bool) {
		t.Helper()

		err := switches.Set(t.Context(), name, on)
		if err != nil {
			t.Fatalf("turn %s: %v", name, err)
		}
	}
	expect := func(what string, answer botkittest.Answer, want string) {
		t.Helper()

		if got := answer.Text(); !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("%s: the bot said %q, want %q", what, got, want)
		}
	}

	expect("feed with all on", room.Write(ana, botkittest.Tag+" use feed {}"), "Fed.")

	turn(pond, false)
	expect("feed with the pond off", room.Write(ana, botkittest.Tag+" use feed {}"), `There is no tool called "feed"`)
	expect("water with the pond off", room.Write(ana, "!water"), "Watered.")

	turn(pond, true)
	turn(garden, false)
	expect("feed with the garden off", room.Write(ana, botkittest.Tag+" use feed {}"), `There is no tool called "feed"`)
	expect("water with the garden off", room.Write(ana, "!water"), "`!water` is switched off.")
	expect("a message with the garden off", room.Write(ana, "hello"), "")
	expect("a new member with the garden off", room.Join("luis"), "")

	expectOnlyUpkeep(t, room)

	want := []module.Feature{
		{Name: garden, About: "Grows things."},
		{Name: pond, About: "Has fish.", Of: garden, On: true},
	}
	if got := switches.List(); !slices.Equal(got, want) {
		t.Errorf("the features are %+v, want %+v", got, want)
	}

	turn(garden, true)
	expect("water with the garden on again", room.Write(ana, "!water"), "Watered.")

	err := switches.Set(t.Context(), "shed", false)
	if !errors.Is(err, module.ErrNoFeature) {
		t.Errorf("turning off what the bot does not have gave %v", err)
	}
}

// expectOnlyUpkeep checks what is left of the garden while it is off.
func expectOnlyUpkeep(t *testing.T, room *botkittest.Room) {
	t.Helper()

	if help := room.Write(ana, "!help").Text(); strings.Contains(help, water) {
		t.Errorf("the help still lists a command that is off: %s", help)
	}

	if got := room.Advance(time.Hour).Text(); got != "Raked." {
		t.Errorf("the jobs with the garden off said %q, want only the one that always runs", got)
	}
}
