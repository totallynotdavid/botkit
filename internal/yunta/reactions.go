package yunta

import (
	"context"
	"log/slog"
	"unicode/utf8"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	reactionsFeature = "reactions"

	// maxEmoji is long enough for an emoji made of several, such as a family.
	maxEmoji = 16

	onQuoted = "the one they replied to"
)

const reactionsGuide = `Reacting with an emoji:
- Decide for each message. Most need no reaction, and a plain question never does.
- React to what is funny, to good news, to thanks, to a decision, to kindness, or to something that went wrong.
- Choose an emoji that fits this very message. 👍 is the last resort.
- A reaction can come with your answer or take its place. Do not say the same thing with both.
- Put one reaction on a message at most, and none on your own.`

type reactions struct {
	log *slog.Logger
}

func (r reactions) module() module.Module {
	type reaction struct {
		Emoji  string `about:"One emoji. Leave it out to take your reaction back"         optional:"true"`
		Target string `about:"The message that you answer, or the one that it replies to" choices:"their message,the one they replied to"`
	}

	return module.Module{
		Name: reactionsFeature, About: "Reacts to messages with an emoji.", Guide: reactionsGuide,
		Tools: []module.Tool{{
			Name:        "react",
			Description: "Put an emoji on a message.",
			Place:       module.InBoth,
			Run: module.Takes(func(ctx context.Context, req module.Request, asked reaction) (string, error) {
				return r.react(ctx, req, asked.Emoji, asked.Target == onQuoted)
			}),
		}},
	}
}

func (r reactions) react(ctx context.Context, req module.Request, emoji string, isOnQuoted bool) (string, error) {
	if utf8.RuneCountInString(emoji) > maxEmoji {
		return "", messaging.Refuse("That is more than one emoji.")
	}

	set := req.Chat.React

	switch {
	case isOnQuoted && req.Message.Quoted == nil:
		return "", messaging.Refuse("Their message replies to no other message.")
	case isOnQuoted:
		set = req.Chat.ReactQuoted
	case req.Message.ID == "":
		return "", messaging.Refuse("There is no message to react to.")
	}

	// A service takes only some emoji, and none of that is worth the answer.
	err := set(ctx, emoji)
	if err != nil {
		r.log.WarnContext(ctx, "could not react to a message", "emoji", emoji, "error", err)

		return "", messaging.Refuse("The reaction did not work. Go on without it.")
	}

	return "Reacted.", nil
}
