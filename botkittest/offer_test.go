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

const (
	shedGuide = "Close the door after you take a tool."
	shedKnows = "The rake is broken."
)

var errLost = errors.New("the map is lost")

// newShed has a tool and a part with another one, and serves only the chat
// "general".
func newShed(context.Context, module.Host) (module.Module, error) {
	tool := func(name string) []module.Tool {
		return []module.Tool{{
			Name: name, Description: "Take something out.", Place: module.InBoth,
			Run: module.Takes(func(context.Context, module.Request, struct{}) (string, error) { return "Taken.", nil }),
		}}
	}

	return module.Module{
		Name: "shed", About: "Holds tools.",
		Tools: tool("take"),
		Guide: shedGuide,
		Knows: func(context.Context, messaging.Address) (string, error) { return shedKnows, nil },
		Serves: func(_ context.Context, chat messaging.Address) (bool, error) {
			return chat == "general", nil
		},
		Parts: []module.Module{{Name: "drawer", About: "Holds nails.", Tools: tool("open")}},
	}, nil
}

func TestABotOffersOnlySomeCommands(t *testing.T) {
	t.Parallel()

	bot := botOf(newGarden)
	bot.Prefix = "/"
	bot.Commands = []string{water}

	room := botkittest.NewServer(t, bot)

	if got := room.Write(ana, "/water").Text(); !strings.Contains(got, "Watered.") {
		t.Errorf("the command on offer said %q", got)
	}

	if got := room.Write(ana, "/help").Text(); strings.Contains(got, water) {
		t.Errorf("a bot that names its commands has a help: %q", got)
	}

	bot.Commands = []string{}
	room = botkittest.NewServer(t, bot)

	if got := room.Write(ana, "/water").Text(); strings.Contains(got, "Watered.") {
		t.Errorf("a command that is not on offer said %q", got)
	}
}

func TestAnAIHasAModuleOnlyInTheChatsThatItServes(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botOf(newShed, botkittest.Puppet))

	for _, tool := range []string{"take", "open"} {
		use := botkittest.Tag + " use " + tool + " {}"

		if got := room.Write(ana, use).Text(); got != "Taken." {
			t.Errorf("%s in the chat that the shed serves said %q", tool, got)
		}

		if got := room.WriteDirect(ana, use).Text(); !strings.Contains(got, "There is no tool") {
			t.Errorf("%s in a direct chat said %q", tool, got)
		}
	}
}

func TestAnAIHearsOnlyOfTheModulesThatItHas(t *testing.T) {
	t.Parallel()

	var (
		tools    module.Toolbox
		switches *module.Switches
	)

	keep := func(_ context.Context, host module.Host) (module.Module, error) {
		switches = host.Switches

		return module.Module{Equip: func(all module.Toolbox) { tools = all }}, nil
	}

	botkittest.NewServer(t, botOf(newShed, keep))

	expect := func(when string, chat messaging.Address, guides []string, known string) {
		t.Helper()

		here, err := tools.In(t.Context(), chat)
		if err != nil {
			t.Fatal(err)
		}

		got, err := here.Known(t.Context(), chat)
		if err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(here.Guides(), guides) || got != known {
			t.Errorf("%s, the AI is guided by %q and knows %q", when, here.Guides(), got)
		}

		if has := here.Has("open"); has != (known != "") {
			t.Errorf("%s, the AI has the tool of the part: %t", when, has)
		}
	}

	expect("in a chat that the shed serves", "general", []string{shedGuide}, shedKnows)
	expect("in another chat", "elsewhere", nil, "")

	err := switches.Set(t.Context(), "shed", false)
	if err != nil {
		t.Fatal(err)
	}

	expect("with the shed off", "general", nil, "")
}

func TestAnAIGetsNoToolsWhenAModuleCannotSayWhereItServes(t *testing.T) {
	t.Parallel()

	var tools module.Toolbox

	lost := func(context.Context, module.Host) (module.Module, error) {
		return module.Module{
			Guide:  shedGuide,
			Serves: func(context.Context, messaging.Address) (bool, error) { return false, errLost },
			Equip:  func(all module.Toolbox) { tools = all },
		}, nil
	}

	botkittest.NewServer(t, botOf(lost))

	_, err := tools.In(t.Context(), "general")
	if !errors.Is(err, errLost) {
		t.Errorf("In failed with %v, want the error of the module", err)
	}
}
