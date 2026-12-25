package discord

import (
	"context"
	"fmt"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/risinghq/botkit/messaging"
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

	switch {
	case spec.Private:
		request.PermissionOverwrites, err = server.private(spec.Members, spec.Roles)
		if err != nil {
			return messaging.NewPlace{}, err
		}
	case spec.Announcements:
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
	// The role with the server's own ID is @everyone.
	everyone := api.RolePermissionOverwrite{RoleID: g.ID, Deny: api.PermissionSendMessages}

	return append([]api.PermissionOverwrite{everyone}, g.staff(api.PermissionSendMessages)...)
}

// private shows a channel only to members, roles, the bot and the roles that
// run the server.
func (g guild) private(members, roles []messaging.Address) ([]api.PermissionOverwrite, error) {
	const talk = api.PermissionViewChannel | api.PermissionSendMessages

	rules := []api.PermissionOverwrite{api.RolePermissionOverwrite{RoleID: g.ID, Deny: api.PermissionViewChannel}}
	rules = append(rules, g.staff(talk)...)

	for _, member := range members {
		user, err := parseID(member)
		if err != nil {
			return nil, err
		}

		rules = append(rules, api.MemberPermissionOverwrite{UserID: user, Allow: talk})
	}

	for _, each := range roles {
		role, err := parseID(each)
		if err != nil {
			return nil, err
		}

		rules = append(rules, api.RolePermissionOverwrite{RoleID: role, Allow: talk})
	}

	return rules, nil
}

// staff allows the bot, and each role that runs the server, what allow names.
func (g guild) staff(allow api.Permissions) []api.PermissionOverwrite {
	rules := []api.PermissionOverwrite{
		api.MemberPermissionOverwrite{UserID: g.client.ID(), Allow: api.PermissionViewChannel | api.PermissionSendMessages},
	}

	for role := range g.client.Caches.Roles(g.ID) {
		runs := role.Permissions.Has(api.PermissionManageChannels) || role.Permissions.Has(api.PermissionManageGuild)
		if runs && role.ID != g.ID {
			rules = append(rules, api.RolePermissionOverwrite{RoleID: role.ID, Allow: allow})
		}
	}

	return rules
}

func entity(channel api.GuildChannel) messaging.Entity {
	return messaging.Entity{Address: address(channel.ID()), Name: channel.Name(), Mention: channel.Mention()}
}
