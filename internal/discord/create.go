package discord

import (
	"context"
	"fmt"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/totallynotdavid/botkit/messaging"
)

// CreateChat makes a text channel outside every category, so that it has the
// server's own permissions. A channel has no admins of its own.
func (c *Client) CreateChat(
	ctx context.Context, community, _ messaging.Address, spec messaging.ChatSpec,
) (messaging.NewPlace, error) {
	server, err := c.guild(community)
	if err != nil {
		return messaging.NewPlace{}, err
	}

	// A news channel would need a server with Discord's Community setting on.
	request := api.GuildTextChannelCreate{Name: spec.Name}
	if spec.Announcements {
		request.PermissionOverwrites = server.readOnly()
	}

	made, err := server.client.Rest.CreateGuildChannel(server.ID, request, rest.WithCtx(ctx))

	switch {
	case err == nil:
		return messaging.NewPlace{Entity: entity(made)}, nil
	case hasCode(err, rest.JSONErrorCodeLackPermissionsToPerformAction, rest.JSONErrorCodeMissingAccess):
		return messaging.NewPlace{}, messaging.Deny("Discord doesn't let me do that here. Check my role and its permissions.")
	case hasCode(err, rest.JSONErrorCodeMaximumGuildChannelsReached):
		return messaging.NewPlace{}, messaging.Refuse("This server has as many channels as Discord allows.")
	case hasCode(err, rest.JSONErrorCodeInvalidFormBody):
		return messaging.NewPlace{}, messaging.Refuse("Discord doesn't take that name. Try another one.")
	default:
		return messaging.NewPlace{}, fmt.Errorf("create channel: %w", err)
	}
}

// readOnly lets only the bot and the roles that run the server write in a
// channel. Discord lets a bot set only permissions that it has itself.
func (g guild) readOnly() []api.PermissionOverwrite {
	rules := []api.PermissionOverwrite{
		// The role with the server's own ID is @everyone.
		api.RolePermissionOverwrite{RoleID: g.ID, Deny: api.PermissionSendMessages},
		api.MemberPermissionOverwrite{
			UserID: g.client.ID(), Allow: api.PermissionViewChannel | api.PermissionSendMessages,
		},
	}

	for role := range g.client.Caches.Roles(g.ID) {
		runs := role.Permissions.Has(api.PermissionManageChannels) || role.Permissions.Has(api.PermissionManageGuild)
		if runs && role.ID != g.ID {
			rules = append(rules, api.RolePermissionOverwrite{RoleID: role.ID, Allow: api.PermissionSendMessages})
		}
	}

	return rules
}

func entity(channel api.GuildChannel) messaging.Entity {
	return messaging.Entity{Address: address(channel.ID()), Name: channel.Name(), Mention: channel.Mention()}
}
