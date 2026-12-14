// Package places makes the chats of a community from the chat: a group or a
// channel in it, a whole community, or a public channel that belongs to none.
package places

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/module"
)

const (
	group     = "group"
	channel   = "channel"
	community = "community"

	// maxName is the longest name Discord takes. WhatsApp refuses a shorter one
	// itself.
	maxName = 100
)

type places struct {
	log     *slog.Logger
	isOwner func(ctx context.Context, user bot.Address) (bool, error)
}

// New sets the feature up.
func New(_ context.Context, host module.Host) (module.Module, error) {
	feature := &places{log: host.Log, isOwner: host.IsOwner}

	return module.Module{
		Commands: []module.Command{{
			Name:        "create",
			Description: "Makes a group, a channel or a community",
			Place:       module.InBoth,
			Usage:       "create <group | channel | community> <name>",
			Examples:    []string{"create group Book club", "create channel News", "create community Chess fans"},
			Params: []bot.Param{
				{Name: "kind", Description: "What to make", Choices: []string{group, channel, community}},
				{Name: "name", Description: "Its name"},
			},
			Run: feature.create,
		}},
	}, nil
}

func (p *places) create(ctx context.Context, req module.Request) error {
	kind, rest := module.CutWord(req.Args)

	name := strings.Join(strings.Fields(rest), " ")
	if name == "" {
		return req.Incomplete()
	}

	if utf8.RuneCountInString(name) > maxName {
		return bot.Refuse("That name is too long. Keep it under %d characters.", maxName)
	}

	switch strings.ToLower(kind) {
	case group:
		return p.add(ctx, req, group, name)
	case channel:
		return p.createChannel(ctx, req, name)
	case community:
		return p.createCommunity(ctx, req, name)
	default:
		return req.Incomplete()
	}
}

func (p *places) createCommunity(ctx context.Context, req module.Request, name string) error {
	founder, founds := req.Founder()
	if !founds {
		return bot.Refuse("I can't make a community on this service. Make it yourself, then add me to it.")
	}

	return p.found(ctx, req, community, func() (bot.NewPlace, error) {
		return founder.CreateCommunity(ctx, req.Message.User, name)
	})
}

// createChannel makes a channel of the community where the service has those,
// as on Discord, and a public one elsewhere.
func (p *places) createChannel(ctx context.Context, req module.Request, name string) error {
	founder, founds := req.Founder()
	if !founds {
		return p.add(ctx, req, channel, name)
	}

	return p.found(ctx, req, channel, func() (bot.NewPlace, error) {
		return founder.CreateBroadcast(ctx, name)
	})
}

// found makes a place that belongs to the bot's own account, which only the
// people who run the bot may ask for.
func (p *places) found(
	ctx context.Context, req module.Request, kind string, start func() (bot.NewPlace, error),
) error {
	owner, err := p.isOwner(ctx, req.Message.User)
	if err != nil {
		return fmt.Errorf("check who runs the bot: %w", err)
	}

	if !owner {
		return bot.Deny("Only the people who run this bot can do that: it would belong to the bot's own account.")
	}

	place, err := start()

	return p.report(ctx, req, kind, place, err)
}

// add makes a chat in the community of the request.
func (p *places) add(ctx context.Context, req module.Request, kind, name string) error {
	if req.Server == nil {
		return bot.Refuse("Write me that in the community where the %s should be.", kind)
	}

	err := req.Authorize(ctx, bot.AddChat, "")
	if err != nil {
		return err
	}

	maker, err := req.ChatMaker()
	if err != nil {
		return err
	}

	place, err := maker.CreateChat(ctx, req.Message.Community, req.Message.User, name)

	return p.report(ctx, req, kind, place, err)
}

func (p *places) report(ctx context.Context, req module.Request, kind string, place bot.NewPlace, err error) error {
	if err != nil {
		return fmt.Errorf("make a %s: %w", kind, err)
	}

	p.log.InfoContext(ctx, "place_created", "kind", kind, "place", place.Address, "by", req.Message.User)

	text := fmt.Sprintf("I made the %s %s.", kind, place.Mention)
	if place.Link != "" {
		text += " Enter with this link: " + place.Link
	}

	if place.Pending {
		text += "\nI could not make you an admin yet. Enter with the link and I will."
	}

	return req.Reply(ctx, "%s", text)
}
