// Package welcome is the module that greets new members.
package welcome

import (
	"context"
	"fmt"
	"strings"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/module"
)

const (
	// userPlaceholder is where a greeting mentions the new member.
	userPlaceholder = "{user}"

	textKey = "text"
	// channelKey is unset while greetings go to the community's lobby.
	channelKey = "channel"
)

type welcome struct {
	settings *module.Settings
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	settings, err := module.OpenSettings(ctx, host, "welcome")
	if err != nil {
		return module.Module{}, fmt.Errorf("set up welcome: %w", err)
	}

	feature := &welcome{settings: settings}

	return module.Module{
		Commands: []module.Command{{
			Name:        "welcome",
			Description: "Greet new members",
			Usage:       "welcome [set <text> | channel <#channel | here> | test | off]",
			Examples: []string{
				"welcome set Hi {user}, read #rules first!", "welcome channel #general", "welcome test", "welcome off",
			},
			Params: []bot.Param{
				{Name: "change", Description: "What to do", Choices: []string{"set", "channel", "test", "off"}},
				{Name: "value", Description: "The greeting for set, or the channel for channel"},
			},
			Run: feature.configure,
		}},
		OnJoin: feature.greet,
	}, nil
}

func (w *welcome) greet(ctx context.Context, join bot.MemberJoined, chat *bot.Chat) error {
	text, err := w.settings.Get(ctx, join.Community, textKey)
	if err != nil || text == "" {
		return err
	}

	channel, err := w.settings.Get(ctx, join.Community, channelKey)
	if err != nil {
		return err
	}

	recipient := bot.Address(channel)
	if recipient == "" {
		recipient = join.Lobby
	}

	if recipient == "" {
		return nil
	}

	err = chat.SendTo(ctx, recipient, strings.ReplaceAll(text, userPlaceholder, join.Mention))
	if err != nil {
		return fmt.Errorf("greet in %s: %w", recipient, err)
	}

	return nil
}

func (w *welcome) configure(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, bot.ManageCommunity, "")
	if err != nil {
		return err
	}

	verb, rest := module.CutWord(req.Args)

	switch {
	case verb == "":
		return w.show(ctx, req)
	case verb == "set" && rest != "":
		return w.set(ctx, req, rest)
	case verb == "channel" && rest != "":
		return w.settings.SetChannel(ctx, req, channelKey, rest)
	case verb == "test":
		return w.test(ctx, req)
	case verb == "off":
		return w.settings.Set(ctx, req.Message.Community, textKey, "")
	default:
		return req.Incomplete()
	}
}

func (w *welcome) show(ctx context.Context, req module.Request) error {
	text, err := w.settings.Get(ctx, req.Message.Community, textKey)
	if err != nil {
		return err
	}

	if text == "" {
		return req.Reply(ctx, "I don't greet new members. Start with `%swelcome set Hi {user}!`", req.Prefix)
	}

	return req.Reply(ctx, "I greet new members with:\n%s", text)
}

func (w *welcome) set(ctx context.Context, req module.Request, text string) error {
	err := module.CheckLength(text)
	if err != nil {
		return err
	}

	return w.settings.Set(ctx, req.Message.Community, textKey, text)
}

// test greets the author in the same chat, so a moderator can check the text
// without showing it to everyone.
func (w *welcome) test(ctx context.Context, req module.Request) error {
	text, err := w.settings.Get(ctx, req.Message.Community, textKey)
	if err != nil {
		return err
	}

	if text == "" {
		return bot.Refuse("There is no greeting yet. Start with `%swelcome set Hi {user}!`", req.Prefix)
	}

	author, err := req.Member(ctx, string(req.Message.User))
	if err != nil {
		return err
	}

	return req.Reply(ctx, "%s", strings.ReplaceAll(text, userPlaceholder, author.Mention))
}
