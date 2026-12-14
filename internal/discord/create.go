package discord

import (
	"context"
	"fmt"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// CreateChat makes a text channel outside every category, so that it has the
// server's own permissions. A channel has no admins of its own.
func (c *Client) CreateChat(
	ctx context.Context, community, _ bot.Address, name string,
) (bot.NewPlace, error) {
	server, err := c.guild(community)
	if err != nil {
		return bot.NewPlace{}, err
	}

	made, err := server.client.Rest.CreateGuildChannel(
		server.ID, api.GuildTextChannelCreate{Name: name}, rest.WithCtx(ctx))

	switch {
	case err == nil:
		return bot.NewPlace{Entity: entity(made)}, nil
	case hasCode(err, rest.JSONErrorCodeLackPermissionsToPerformAction, rest.JSONErrorCodeMissingAccess):
		return bot.NewPlace{}, bot.Deny("Discord doesn't let me do that here. Check my role and its permissions.")
	case hasCode(err, rest.JSONErrorCodeMaximumGuildChannelsReached):
		return bot.NewPlace{}, bot.Refuse("This server has as many channels as Discord allows.")
	case hasCode(err, rest.JSONErrorCodeInvalidFormBody):
		return bot.NewPlace{}, bot.Refuse("Discord doesn't take that name. Try another one.")
	default:
		return bot.NewPlace{}, fmt.Errorf("create channel: %w", err)
	}
}

func entity(channel api.GuildChannel) bot.Entity {
	return bot.Entity{Address: address(channel.ID()), Name: channel.Name(), Mention: channel.Mention()}
}
