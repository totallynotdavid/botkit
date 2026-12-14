package discord

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	disgobot "github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/omit"
	"github.com/disgoorg/snowflake/v2"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// guild is a server as the running session knows it.
type guild struct {
	api.CacheGuild

	client *disgobot.Client
}

func (c *Client) guild(community bot.Address) (guild, error) {
	client, err := c.connected()
	if err != nil {
		return guild{}, err
	}

	serverID, err := parseID(community)
	if err != nil {
		return guild{}, err
	}

	// Discord sends the servers one by one after it accepts the bot.
	found, ok := client.Caches.Guild(serverID)
	if !ok {
		return guild{}, bot.Refuse("I'm still starting up here. Try again in a moment.")
	}

	return guild{CacheGuild: found, client: client}, nil
}

func (c *Client) FindMember(ctx context.Context, community bot.Address, ref string) (bot.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return bot.Entity{}, err
	}

	unknown := bot.Refuse("I can't find the member %s here. Mention them or give their ID.", ref)

	userID, ok := mentioned(ref, "@!", "@")
	if !ok {
		return bot.Entity{}, unknown
	}

	member, err := server.client.Rest.GetMember(server.ID, userID, rest.WithCtx(ctx))
	if hasCode(err, rest.JSONErrorCodeUnknownMember, rest.JSONErrorCodeUnknownUser) {
		return bot.Entity{}, unknown
	}

	if err != nil {
		return bot.Entity{}, fmt.Errorf("get member %s: %w", userID, err)
	}

	return bot.Entity{Address: address(userID), Name: member.EffectiveName(), Mention: member.Mention()}, nil
}

func (c *Client) FindRole(_ context.Context, community bot.Address, ref string) (bot.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return bot.Entity{}, err
	}

	roleID, _ := mentioned(ref, "@&")

	var named []bot.Entity

	for role := range server.client.Caches.Roles(server.ID) {
		// The role with the server's own ID is @everyone.
		if role.ID == server.ID {
			continue
		}

		found := bot.Entity{Address: address(role.ID), Name: role.Name, Mention: role.Mention()}
		if role.ID == roleID {
			return found, nil
		}

		if strings.EqualFold(role.Name, strings.TrimPrefix(ref, "@")) {
			named = append(named, found)
		}
	}

	return only(named, "role", ref)
}

func (c *Client) FindChannel(_ context.Context, community bot.Address, ref string) (bot.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return bot.Entity{}, err
	}

	channelID, _ := mentioned(ref, "#")

	var named []bot.Entity

	for channel := range server.client.Caches.ChannelsForGuild(server.ID) {
		if channel.Type() != api.ChannelTypeGuildText && channel.Type() != api.ChannelTypeGuildNews {
			continue
		}

		found := bot.Entity{Address: address(channel.ID()), Name: channel.Name(), Mention: channel.Mention()}
		if channel.ID() == channelID {
			return found, nil
		}

		if strings.EqualFold(channel.Name(), strings.TrimPrefix(ref, "#")) {
			named = append(named, found)
		}
	}

	return only(named, "channel", ref)
}

// only returns the one entity called ref. Discord lets several share a name.
func only(named []bot.Entity, kind, ref string) (bot.Entity, error) {
	switch len(named) {
	case 0:
		return bot.Entity{}, bot.Refuse("I can't find the %s %s here.", kind, ref)
	case 1:
		return named[0], nil
	default:
		return bot.Entity{}, bot.Refuse("There is more than one %s called %s. Mention it or give its ID.", kind, ref)
	}
}

// mentioned reads the ID in a mention such as <@123>, an address such as
// 123@discord, or a bare ID. The sigils are what may stand between < and the ID.
func mentioned(ref string, sigils ...string) (snowflake.ID, bool) {
	if inner, ok := strings.CutPrefix(ref, "<"); ok {
		inner, ok = strings.CutSuffix(inner, ">")
		if !ok {
			return 0, false
		}

		for _, sigil := range sigils {
			digits, found := strings.CutPrefix(inner, sigil)
			if found {
				id, err := parseSnowflake(digits)

				return id, err == nil
			}
		}

		return 0, false
	}

	id, err := parseSnowflake(strings.TrimSuffix(ref, addressSuffix))

	return id, err == nil
}

func (c *Client) GiveRole(ctx context.Context, community, member, role bot.Address) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		id, err := parseID(role)
		if err != nil {
			return err
		}

		return server.client.Rest.AddMemberRole(server.ID, user, id, rest.WithCtx(ctx))
	})
}

func (c *Client) TakeRole(ctx context.Context, community, member, role bot.Address) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		id, err := parseID(role)
		if err != nil {
			return err
		}

		return server.client.Rest.RemoveMemberRole(server.ID, user, id, rest.WithCtx(ctx))
	})
}

func (c *Client) TimeOut(
	ctx context.Context, community, member bot.Address, until time.Time, reason string,
) error {
	end := omit.NewNilPtr[time.Time]()
	if !until.IsZero() {
		end = omit.NewPtr(until)
	}

	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		_, err := server.client.Rest.UpdateMember(server.ID, user, api.MemberUpdate{CommunicationDisabledUntil: end},
			rest.WithCtx(ctx), rest.WithReason(reason))

		return err //nolint:wrapcheck // manage wraps it.
	})
}

func (c *Client) Kick(ctx context.Context, community, member bot.Address, reason string) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		return server.client.Rest.RemoveMember(server.ID, user, rest.WithCtx(ctx), rest.WithReason(reason))
	})
}

// manage runs change on member, and turns what Discord refuses into words for
// the user. Authorize checks first, but the server may change in between.
func (c *Client) manage(
	community, member bot.Address, change func(server guild, user snowflake.ID) error,
) error {
	server, err := c.guild(community)
	if err != nil {
		return err
	}

	user, err := parseID(member)
	if err != nil {
		return err
	}

	err = change(server, user)

	switch {
	case err == nil:
		return nil
	case hasCode(err, rest.JSONErrorCodeLackPermissionsToPerformAction, rest.JSONErrorCodeMissingAccess):
		return bot.Deny("Discord doesn't let me do that here. Check my role and its permissions.")
	case hasCode(err, rest.JSONErrorCodeUnknownMember, rest.JSONErrorCodeUnknownUser):
		return bot.Refuse("That member is no longer here.")
	case hasCode(err, rest.JSONErrorCodeUnknownRole):
		return bot.Refuse("That role no longer exists.")
	default:
		return fmt.Errorf("change member %s: %w", member, err)
	}
}

func hasCode(err error, codes ...rest.JSONErrorCode) bool {
	failed, ok := errors.AsType[*rest.Error](err)
	if !ok {
		return false
	}

	return slices.Contains(codes, failed.Code)
}
