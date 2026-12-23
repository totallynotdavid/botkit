package botkittest

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const uses = "use "

// Puppet is a module that stands in for an AI. Put it in the Modules of a bot, and
// a message such as
//
//	use find_order {"number": 5}
//
// uses that tool for whoever wrote it. The bot then says what the tool returned,
// or its error after "error: ". What follows the input is ignored, and is part of
// the message that the tool sees.
func Puppet(context.Context, module.Host) (module.Module, error) {
	var tools module.Toolbox

	return module.Module{
		Equip: func(all module.Toolbox) { tools = all },
		Wants: func(msg messaging.Message) bool { return strings.HasPrefix(msg.WithoutTag(), uses) },
		OnMessage: func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
			name, rest := module.CutWord(strings.TrimPrefix(msg.WithoutTag(), uses))

			var input json.RawMessage

			err := json.NewDecoder(strings.NewReader(rest)).Decode(&input)
			if err != nil {
				return chat.Send(ctx, "error: the input is not JSON: "+err.Error())
			}

			said, err := tools.Use(ctx, msg, chat, name, input)
			if err != nil {
				said = "error: " + err.Error()
			}

			return chat.Send(ctx, said)
		},
	}, nil
}
