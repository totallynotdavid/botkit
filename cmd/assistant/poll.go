package main

import (
	"context"

	"github.com/risinghq/botkit/messaging"
)

func pollTools() tools {
	type vote struct {
		Question string
		Options  []string
		Several  bool
	}

	return tools{newTool("poll", "Ask this chat to vote, when someone asks for a poll or a vote. "+
		"The chat shows the poll and its votes, so do not repeat it in your answer.",
		[]field{
			{name: "question", takes: aString("What to vote on")},
			{name: "options", takes: listOf(aString("One of 2 to 10 options, of up to 55 characters"))},
			{name: "several", takes: aBool("Whether a person may choose more than one"), optional: true},
		},
		func(ctx context.Context, from caller, asked vote) (string, error) {
			return "Sent.", from.chat.SendPoll(ctx, messaging.Poll(asked))
		})}
}
