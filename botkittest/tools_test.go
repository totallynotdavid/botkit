package botkittest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

type parcel struct {
	To     string   `about:"Who gets it"`
	Things []string `about:"What is in it"`
	Weight int      `json:"kilos"          optional:"true"`
	Speed  string   `choices:"slow,fast"   optional:"true"`
	Gift   bool     `optional:"true"`
}

func newPost(context.Context, module.Host) (module.Module, error) {
	return module.Module{Tools: []module.Tool{{
		Name: "send", Description: "Send a parcel.", Place: module.InBoth,
		Run: module.Takes(func(_ context.Context, req module.Request, it parcel) (string, error) {
			return fmt.Sprintf("%s sends %+v", req.Message.PushName, it), nil
		}),
	}, {
		Name: "close", Description: "Close the post office.",
		Does: []messaging.Action{messaging.ArrangeChats},
		Run: module.Takes(func(ctx context.Context, req module.Request, _ struct{}) (string, error) {
			return "Closed.", req.Authorize(ctx, messaging.ManageCommunity, "")
		}),
	}}}, nil
}

func TestABotAsksPermissionForWhatItsToolsDo(t *testing.T) {
	t.Parallel()

	withAI := botkittest.NewServer(t, botOf(botkittest.Puppet, newPost)).Duties()
	if !withAI.InCommunities || !slices.Equal(withAI.Does, []messaging.Action{messaging.ArrangeChats}) {
		t.Errorf("a bot with an AI has the duties %+v, want what its tools do", withAI)
	}

	withoutAI := botkittest.NewServer(t, botOf(newPost)).Duties()
	if len(withoutAI.Does) != 0 {
		t.Errorf("a bot without an AI has the duties %+v, want none of the tools'", withoutAI)
	}
}

func TestAToolActsForWhoeverWroteToTheBot(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botOf(botkittest.Puppet, newPost))

	for _, test := range []struct{ from, use, want string }{
		{
			ana, `send {"to": "luis", "things": ["tea", "milk"], "kilos": 2, "speed": "fast", "gift": true}`,
			"ana sends {To:luis Things:[tea milk] Weight:2 Speed:fast Gift:true}",
		},
		{ana, `send {"to": 5}`, "error: The input does not match the tool"},
		{ana, "close {}", "error: "},
		{"owner", "close {}", "Closed."},
		{ana, "dance {}", `error: There is no tool called "dance".`},
	} {
		got := room.Write(test.from, botkittest.Tag+" use "+test.use).Text()
		if !strings.HasPrefix(got, test.want) {
			t.Errorf("%s: %s got %q, want %q", test.from, test.use, got, test.want)
		}
	}

	if got, want := room.WriteDirect("owner", "use close {}").Text(), "error: That only works inside a server or a group."; got != want {
		t.Errorf("in a direct chat the bot said %q, want %q", got, want)
	}
}

func TestAToolDescribesItsInput(t *testing.T) {
	t.Parallel()

	built, err := newPost(t.Context(), module.Host{})
	if err != nil {
		t.Fatal(err)
	}

	properties, required := built.Tools[0].Run.Schema()

	got, err := json.Marshal([]any{properties, required})
	if err != nil {
		t.Fatal(err)
	}

	const want = `[{"gift":{"type":"boolean"},"kilos":{"type":"integer"},"speed":{"enum":["slow","fast"],"type":"string"},` +
		`"things":{"description":"What is in it","items":{"type":"string"},"type":"array"},` +
		`"to":{"description":"Who gets it","type":"string"}},["to","things"]]`
	if string(got) != want {
		t.Errorf("the schema is %s, want %s", got, want)
	}
}
