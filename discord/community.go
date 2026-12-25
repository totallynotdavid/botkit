package discord

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"time"

	disgobot "github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/omit"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/messaging"
)

// announcements is the usual name of the channel for news.
const announcements = "announcements"

// guild is a server as the running session knows it.
type guild struct {
	api.CacheGuild

	client *disgobot.Client
	// needed are the permissions the bot asks every server for.
	needed []rule
}

func (c *Client) guild(community messaging.Address) (guild, error) {
	running, err := c.running()
	if err != nil {
		return guild{}, err
	}

	serverID, err := parseID(community)
	if err != nil {
		return guild{}, err
	}

	// Discord sends the servers one by one after it accepts the bot.
	found, ok := running.client.Caches.Guild(serverID)
	if !ok {
		return guild{}, messaging.Refuse("I'm still starting up here. Try again in a moment.")
	}

	return guild{CacheGuild: found, client: running.client, needed: running.needed}, nil
}

func (c *Client) FindMember(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return messaging.Entity{}, err
	}

	unknown := messaging.Refuse("I can't find the member %s here. Mention them or give their ID.", ref)

	userID, ok := mentioned(ref, "@!", "@")
	if !ok {
		return messaging.Entity{}, unknown
	}

	member, err := server.client.Rest.GetMember(server.ID, userID, rest.WithCtx(ctx))
	if hasCode(err, rest.JSONErrorCodeUnknownMember, rest.JSONErrorCodeUnknownUser) {
		return messaging.Entity{}, unknown
	}

	if err != nil {
		return messaging.Entity{}, fmt.Errorf("get member %s: %w", userID, err)
	}

	return messaging.Entity{Address: address(userID), Name: member.EffectiveName(), Mention: member.Mention()}, nil
}

func (c *Client) FindRole(_ context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return messaging.Entity{}, err
	}

	roleID, _ := mentioned(ref, "@&")

	var named []messaging.Entity

	for role := range server.client.Caches.Roles(server.ID) {
		// The role with the server's own ID is @everyone.
		if role.ID == server.ID {
			continue
		}

		found := messaging.Entity{Address: address(role.ID), Name: role.Name, Mention: role.Mention()}
		if role.ID == roleID {
			return found, nil
		}

		if strings.EqualFold(role.Name, strings.TrimPrefix(ref, "@")) {
			named = append(named, found)
		}
	}

	return only(named, "role", ref)
}

func (c *Client) FindChannel(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return messaging.Entity{}, err
	}

	channelID, _ := mentioned(ref, "#")

	var named []api.GuildChannel

	for channel := range server.textChannels() {
		if channel.ID() == channelID {
			return server.writable(ctx, channel)
		}

		if strings.EqualFold(channel.Name(), strings.TrimPrefix(ref, "#")) {
			named = append(named, channel)
		}
	}

	channel, err := only(named, "channel", ref)
	if err != nil {
		return messaging.Entity{}, err
	}

	return server.writable(ctx, channel)
}

// ListChannels returns the text channels the bot can see, in the server's order.
func (c *Client) ListChannels(ctx context.Context, community messaging.Address) ([]messaging.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return nil, err
	}

	self, err := server.member(ctx, address(server.client.ID()))
	if err != nil {
		return nil, err
	}

	channels := slices.SortedFunc(server.textChannels(), func(one, other api.GuildChannel) int {
		return cmp.Or(cmp.Compare(one.Position(), other.Position()), cmp.Compare(one.ID(), other.ID()))
	})

	var seen []messaging.Entity

	for _, channel := range channels {
		if server.client.Caches.MemberPermissionsInChannel(channel, self).Has(api.PermissionViewChannel) {
			seen = append(seen, entity(channel))
		}
	}

	return seen, nil
}

// FindAnnouncements returns the channel called announcements, or the server's
// only announcement channel when none has that name.
func (c *Client) FindAnnouncements(ctx context.Context, community messaging.Address) (messaging.Entity, error) {
	server, err := c.guild(community)
	if err != nil {
		return messaging.Entity{}, err
	}

	var named, news []api.GuildChannel

	for channel := range server.textChannels() {
		if strings.EqualFold(channel.Name(), announcements) {
			named = append(named, channel)
		}

		if channel.Type() == api.ChannelTypeGuildNews {
			news = append(news, channel)
		}
	}

	if len(named) == 0 && len(news) == 1 {
		named = news
	}

	if len(named) == 0 {
		return messaging.Entity{}, messaging.Refuse(
			"I don't know which channel is for announcements. Mention it, or name one #%s.", announcements)
	}

	channel, err := only(named, "channel", announcements)
	if err != nil {
		return messaging.Entity{}, err
	}

	return server.writable(ctx, channel)
}

// CommunityName returns the name of the server.
func (c *Client) CommunityName(_ context.Context, community messaging.Address) (string, error) {
	server, err := c.guild(community)
	if err != nil {
		return "", err
	}

	return server.Name, nil
}

// textChannels are the channels a message can be written to by name.
func (g guild) textChannels() iter.Seq[api.GuildChannel] {
	return func(yield func(api.GuildChannel) bool) {
		for channel := range g.client.Caches.ChannelsForGuild(g.ID) {
			isText := channel.Type() == api.ChannelTypeGuildText || channel.Type() == api.ChannelTypeGuildNews
			if isText && !yield(channel) {
				return
			}
		}
	}
}

// writable returns channel for the user, or a refusal when the bot cannot write
// in it.
func (g guild) writable(ctx context.Context, channel api.GuildChannel) (messaging.Entity, error) {
	err := g.needs(ctx, channel, viewChannel(), sendMessages())
	if err != nil {
		return messaging.Entity{}, err
	}

	return entity(channel), nil
}

// only returns the one thing called ref. Discord lets several share a name.
func only[T any](named []T, kind, ref string) (T, error) { //nolint:ireturn // T is what the caller looks for.
	var none T

	switch len(named) {
	case 0:
		return none, messaging.Refuse("I can't find the %s %s here.", kind, ref)
	case 1:
		return named[0], nil
	default:
		return none, messaging.Refuse("There is more than one %s called %s. Mention it or give its ID.", kind, ref)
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

func (c *Client) GiveRole(ctx context.Context, community, member, role messaging.Address) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		id, err := parseID(role)
		if err != nil {
			return err
		}

		return server.client.Rest.AddMemberRole(server.ID, user, id, rest.WithCtx(ctx))
	})
}

func (c *Client) TakeRole(ctx context.Context, community, member, role messaging.Address) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		id, err := parseID(role)
		if err != nil {
			return err
		}

		return server.client.Rest.RemoveMemberRole(server.ID, user, id, rest.WithCtx(ctx))
	})
}

func (c *Client) TimeOut(
	ctx context.Context, community, member messaging.Address, until time.Time, reason string,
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

func (c *Client) Kick(ctx context.Context, community, member messaging.Address, reason string) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		return server.client.Rest.RemoveMember(server.ID, user, rest.WithCtx(ctx), rest.WithReason(reason))
	})
}

// Ban removes member and keeps them out. Their messages stay.
func (c *Client) Ban(ctx context.Context, community, member messaging.Address, reason string) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		return server.client.Rest.AddBan(server.ID, user, 0, rest.WithCtx(ctx), rest.WithReason(reason))
	})
}

func (c *Client) Unban(ctx context.Context, community, member messaging.Address) error {
	return c.manage(community, member, func(server guild, user snowflake.ID) error {
		return server.client.Rest.DeleteBan(server.ID, user, rest.WithCtx(ctx))
	})
}

// manage runs change on member, and turns what Discord refuses into words for
// the user. Authorize checks first, but the server may change in between.
func (c *Client) manage(
	community, member messaging.Address, change func(server guild, user snowflake.ID) error,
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
		return messaging.Deny("Discord doesn't let me do that here. Check my role and its permissions.")
	case hasCode(err, rest.JSONErrorCodeUnknownMember, rest.JSONErrorCodeUnknownUser):
		return messaging.Refuse("That member is no longer here.")
	case hasCode(err, rest.JSONErrorCodeUnknownRole):
		return messaging.Refuse("That role no longer exists.")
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
