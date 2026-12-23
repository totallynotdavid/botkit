// Package polls is the module that asks a chat to vote.
package polls

import (
	"context"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const separator = "|"

// New is a module.New.
func New(context.Context, module.Host) (module.Module, error) {
	return module.Module{Commands: []module.Command{{
		Name:        "poll",
		Description: "Ask this chat to vote",
		Place:       module.InBoth,
		Usage:       "poll <question> | <option> | <option> ...",
		Examples:    []string{"poll When do we meet? | Friday | Saturday"},
		Params: []messaging.Param{{
			Name: "poll", Description: "Such as: When do we meet? | Friday | Saturday", Required: true,
		}},
		Run: run,
	}}}, nil
}

func run(ctx context.Context, req module.Request) error {
	parts := strings.Split(req.Args, separator)
	if len(parts) == 1 {
		return req.Incomplete()
	}

	for index, part := range parts {
		parts[index] = strings.Join(strings.Fields(part), " ")
	}

	err := req.Chat.SendPoll(ctx, messaging.Poll{Question: parts[0], Options: parts[1:]})
	if err != nil {
		return fmt.Errorf("ask the chat: %w", err)
	}

	return nil
}
