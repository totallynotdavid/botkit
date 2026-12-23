package botkittest_test

import (
	"context"
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func TestOverhearReadsWhatNobodyAskedTheBot(t *testing.T) {
	t.Parallel()

	var heard []string

	room := botkittest.NewServer(t, botOf(newEcho, func(context.Context, module.Host) (module.Module, error) {
		return module.Module{
			Commands: []module.Command{{
				Name: "heard", Description: "Say what was heard.", Usage: "heard",
				Run: func(ctx context.Context, req module.Request) error {
					return req.Reply(ctx, "%s", strings.Join(heard, "|"))
				},
			}},
			Overhear: func(_ context.Context, msg messaging.Message) error {
				if msg.Text == "bad" {
					panic("bad")
				}

				heard = append(heard, msg.PushName+": "+msg.WithoutTag())

				return nil
			},
		}, nil
	}), botkittest.Setting("ECHO_SIGN", "!"))

	for _, text := range []string{"one", "bad", "two", botkittest.Tag + " three"} {
		room.Write("ana", text)
	}

	room.WriteDirect("luis", "four")

	for range 2 {
		if got, want := room.Write("ana", "!heard").Text(), "ana: one|ana: two|ana: three|luis: four"; got != want {
			t.Errorf("the module heard %q, want %q", got, want)
		}
	}
}
