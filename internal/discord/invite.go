package discord

import (
	"context"
	"fmt"
	"time"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// inviteLasts is the longest an invite can last without lasting forever.
const inviteLasts = 7 * 24 * time.Hour

// Invite makes a link that lands on a channel. Every link lets a person into the
// whole server.
func (c *Client) Invite(ctx context.Context, community, chat bot.Address) (bot.Invite, error) {
	server, err := c.guild(community)
	if err != nil {
		return bot.Invite{}, err
	}

	channel, err := server.landing(chat)
	if err != nil {
		return bot.Invite{}, err
	}

	err = server.needs(ctx, channel, viewChannel(), createInvite())
	if err != nil {
		return bot.Invite{}, err
	}

	invite, err := server.client.Rest.CreateInvite(
		channel.ID(), api.InviteCreate{MaxAge: new(int(inviteLasts.Seconds()))}, rest.WithCtx(ctx))
	if hasCode(err, rest.JSONErrorCodeLackPermissionsToPerformAction, rest.JSONErrorCodeMissingAccess) {
		return bot.Invite{}, bot.Deny("Discord doesn't let me do that here. Check my role and its permissions.")
	}

	if err != nil {
		return bot.Invite{}, fmt.Errorf("create invite: %w", err)
	}

	return bot.Invite{Link: invite.URL(), Lasts: inviteLasts}, nil
}

// landing returns the channel that chat names. For the server itself it is the
// one where Discord greets new members, or the one with the rules.
//
//nolint:ireturn // a channel of any type.
func (g guild) landing(chat bot.Address) (api.GuildChannel, error) {
	channelID, err := parseID(chat)
	if err != nil {
		return nil, err
	}

	if channelID == g.ID {
		first := g.SystemChannelID
		if first == nil {
			first = g.RulesChannelID
		}

		if first == nil {
			return nil, bot.Refuse("I don't know which channel new members should see first. Name one.")
		}

		channelID = *first
	}

	channel, ok := g.client.Caches.Channel(channelID)
	if !ok || channel.GuildID() != g.ID {
		return nil, bot.Refuse("That channel is no longer here.")
	}

	return channel, nil
}

// mayInvite checks the channel too: it can hide from actor, or take the
// permission away.
func (g guild) mayInvite(actor api.Member, target bot.Address) error {
	channel, err := g.landing(target)
	if err != nil {
		return err
	}

	has := g.client.Caches.MemberPermissionsInChannel(channel, actor)
	if !has.Has(api.PermissionViewChannel, api.PermissionCreateInstantInvite) {
		return bot.Deny("You need the %s permission in that channel to do that.", createInvite().name)
	}

	return nil
}
