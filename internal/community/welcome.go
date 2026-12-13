package community

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/totallynotdavid/botkit/internal/bot"
)

const (
	off = "off"
	// userPlaceholder is where a greeting mentions the new member.
	userPlaceholder = "{user}"
	// maxText bounds what a community stores, so a message with it fits in one
	// Discord message of 2000 characters.
	maxText = 1500
)

// HandleJoin implements bot.JoinHandler. It gives the automatic role and greets
// the member, each if the community set it up. One failing does not stop the
// other.
func (a *App) HandleJoin(ctx context.Context, join bot.MemberJoined, chat *bot.Chat) error {
	return errors.Join(a.giveAutoRole(ctx, join, chat), a.greet(ctx, join.Community, join.Lobby, join.Mention, chat))
}

func (a *App) giveAutoRole(ctx context.Context, join bot.MemberJoined, chat *bot.Chat) error {
	role, err := a.store.setting(ctx, join.Community, autoRole)
	if err != nil || role == "" {
		return err
	}

	server, err := chat.Community()
	if err != nil {
		return fmt.Errorf("reach the community: %w", err)
	}

	err = server.GiveRole(ctx, join.Community, join.User, bot.Address(role))
	if err != nil {
		return fmt.Errorf("give automatic role %s: %w", role, err)
	}

	return nil
}

func (a *App) greet(ctx context.Context, community, lobby bot.Address, mention string, chat *bot.Chat) error {
	text, err := a.store.setting(ctx, community, welcomeText)
	if err != nil || text == "" {
		return err
	}

	channel, err := a.store.setting(ctx, community, welcomeChannel)
	if err != nil {
		return err
	}

	recipient := bot.Address(channel)
	if recipient == "" {
		recipient = lobby
	}

	if recipient == "" {
		return nil
	}

	err = chat.SendTo(ctx, recipient, strings.ReplaceAll(text, userPlaceholder, mention))
	if err != nil {
		return fmt.Errorf("greet in %s: %w", recipient, err)
	}

	return nil
}

func (a *App) welcomeCommand() *serverCommand {
	const name = "welcome"

	return a.command(name, "Greet new members",
		"welcome [set <text> | channel <#channel> | test | off]",
		[]string{"welcome set Hi {user}, read #rules first!", "welcome channel #general", "welcome test", "welcome off"},
		func(ctx context.Context, req request) error {
			err := req.authorize(ctx, bot.ManageCommunity, "")
			if err != nil {
				return err
			}

			verb, rest := cutWord(req.args)

			switch {
			case verb == "":
				return a.showWelcome(ctx, req)
			case verb == "set" && rest != "":
				return a.setWelcome(ctx, req, rest)
			case verb == "channel" && rest != "":
				return a.setChannel(ctx, req, welcomeChannel, rest)
			case verb == "test":
				return a.testWelcome(ctx, req)
			case verb == off:
				return a.store.set(ctx, req.msg.Community, welcomeText, "")
			default:
				return a.usage(name)
			}
		})
}

func (a *App) showWelcome(ctx context.Context, req request) error {
	text, err := a.store.setting(ctx, req.msg.Community, welcomeText)
	if err != nil {
		return err
	}

	if text == "" {
		return req.reply(ctx, "I don't greet new members. Start with `%swelcome set Hi {user}!`", a.prefix)
	}

	return req.reply(ctx, "I greet new members with:\n%s", text)
}

func (a *App) setWelcome(ctx context.Context, req request, text string) error {
	err := checkLength(text)
	if err != nil {
		return err
	}

	return a.store.set(ctx, req.msg.Community, welcomeText, text)
}

// testWelcome greets the author in the same chat, so a moderator can check the
// text without showing it to everyone.
func (a *App) testWelcome(ctx context.Context, req request) error {
	text, err := a.store.setting(ctx, req.msg.Community, welcomeText)
	if err != nil {
		return err
	}

	if text == "" {
		return bot.Refuse("There is no greeting yet. Start with `%swelcome set Hi {user}!`", a.prefix)
	}

	author, err := req.member(ctx, string(req.msg.User))
	if err != nil {
		return err
	}

	return req.reply(ctx, "%s", strings.ReplaceAll(text, userPlaceholder, author.Mention))
}

// setChannel points key at the channel the user named.
func (a *App) setChannel(ctx context.Context, req request, key setting, ref string) error {
	channel, err := req.channel(ctx, ref)
	if err != nil {
		return err
	}

	return a.store.set(ctx, req.msg.Community, key, string(channel.Address))
}

func (a *App) autoroleCommand() *serverCommand {
	const name = "autorole"

	return a.command(name, "Give a role to every new member", "autorole <@role> | off",
		[]string{"autorole @Member", "autorole off"},
		func(ctx context.Context, req request) error {
			err := req.authorize(ctx, bot.ManageCommunity, "")
			if err != nil {
				return err
			}

			switch req.args {
			case "":
				return a.usage(name)
			case off:
				return a.store.set(ctx, req.msg.Community, autoRole, "")
			}

			role, err := req.role(ctx, req.args)
			if err != nil {
				return err
			}

			err = req.authorize(ctx, bot.GrantRole, role.Address)
			if err != nil {
				return err
			}

			return a.store.set(ctx, req.msg.Community, autoRole, string(role.Address))
		})
}

func checkLength(text string) error {
	if utf8.RuneCountInString(text) > maxText {
		return bot.Refuse("That text is too long. Keep it under %d characters.", maxText)
	}

	return nil
}
