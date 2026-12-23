package polls_test

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/polls"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func TestPoll(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ poll, want string }{
		"a poll":            {" When do\nwe meet? |Friday| Saturday ", "When do we meet?\n1. Friday\n2. Saturday"},
		"nothing":           {"", "Something is missing there. See `!help poll`."},
		"no options":        {" Shall we?", "Something is missing there. See `!help poll`."},
		"no question":       {" | yes | no", "A poll needs a question."},
		"one option":        {" Shall we? | yes", "A poll takes 2 to 10 options."},
		"too many options":  {" Which?" + strings.Repeat(" | one", 11), "A poll takes 2 to 10 options."},
		"an empty option":   {" Shall we? | yes |", "Option 2 of the poll is empty."},
		"the same option":   {" Shall we? | yes | yes", "Two options of the poll are the same: yes."},
		"a long option":     {" Shall we? | yes | " + strings.Repeat("ñ", 56), "Option 2 is too long. An option has up to 55 characters."},
		"a long question":   {" " + strings.Repeat("ñ", 256) + " | yes | no", "That question is too long. A poll takes one of up to 255 characters."},
		"the longest there": {" " + strings.Repeat("ñ", 255) + " | y | n", strings.Repeat("ñ", 255) + "\n1. y\n2. n"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room := botkittest.NewServer(t, botkit.Bot{
				Name: "polls", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{polls.New},
			})

			if got := room.Write("ana", "!poll"+test.poll).Text(); got != test.want {
				t.Errorf("the bot said %q, want %q", got, test.want)
			}
		})
	}
}
