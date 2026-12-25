// Package polls is the module that asks a chat to vote.
package polls

import (
	"context"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	name      = "poll"
	separator = "|"
)

// New is a module.New.
func New(context.Context, module.Host) (module.Module, error) {
	return module.Module{Name: "polls", About: "Asks a chat to vote.", Commands: []module.Command{{
		Name:        name,
		Description: "Ask this chat to vote",
		Place:       module.InBoth,
		Usage:       "poll <question> | <option> | <option> ...",
		Examples:    []string{"poll When do we meet? | Friday | Saturday"},
		Params: []messaging.Param{{
			Name: name, Description: "Such as: When do we meet? | Friday | Saturday", Required: true,
		}},
		Run: run,
	}}, Tools: []module.Tool{{
		Name: name,
		Description: "Ask this chat to vote, when someone asks for a poll or a vote. " +
			"The chat shows the poll and its votes, so do not repeat it in your answer.",
		Place: module.InBoth,
		Run:   module.Takes(ask),
	}}}, nil
}

type vote struct {
	Question string   `about:"What to vote on"`
	Options  []string `about:"2 to 12 options, each of a few words. Discord takes up to 10"`
	Several  bool     `about:"Whether a person may choose more than one"                    optional:"true"`
}

func ask(ctx context.Context, req module.Request, asked vote) (string, error) {
	err := req.Chat.SendPoll(ctx, messaging.Poll(asked))
	if err != nil {
		return "", fmt.Errorf("ask the chat: %w", err)
	}

	return "Sent.", nil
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
