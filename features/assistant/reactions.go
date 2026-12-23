package assistant

import (
	"context"

	"github.com/risinghq/botkit/module"
)

// reaction takes only emoji that every service has. Telegram allows few.
type reaction struct {
	Emoji string `choices:"👍,👎,❤️,🔥,🎉,👏,🙏,🤔,😢,🤣,👀,💯"`
}

func reactionTools() []module.Tool {
	return []module.Tool{{
		Name: "react",
		Description: "Put an emoji on the message you answer, when someone asks for a reaction, " +
			"or when an emoji says all there is to say, as after a thank you.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked reaction) (string, error) {
			return "Reacted.", req.Chat.React(ctx, asked.Emoji)
		}),
	}}
}
