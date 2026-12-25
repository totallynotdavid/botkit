package whatsapp

import (
	"context"
	"errors"
	"fmt"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/risinghq/botkit/messaging"
)

var (
	_ messaging.ChatMaker = (*Client)(nil)
	_ messaging.Founder   = (*Client)(nil)
)

// CreateChat makes a group in a WhatsApp community.
func (c *Client) CreateChat(
	ctx context.Context, community, creator messaging.Address, spec messaging.ChatSpec,
) (messaging.NewPlace, error) {
	// Any member of a WhatsApp community can join its groups.
	if spec.Private {
		return messaging.NewPlace{}, messaging.Refuse("WhatsApp has no private chats in a community.")
	}

	parent, err := parseJID(community)
	if err != nil {
		return messaging.NewPlace{}, err
	}

	person, err := parseJID(creator)
	if err != nil {
		return messaging.NewPlace{}, err
	}

	request := whatsmeow.ReqCreateGroup{
		Name:              spec.Name,
		GroupLinkedParent: types.GroupLinkedParent{LinkedParentJID: parent},
		GroupAnnounce:     types.GroupAnnounce{IsAnnounce: spec.Announcements},
	}
	// WhatsApp adds the bot's own account itself.
	if !c.isOwn(person) {
		request.Participants = []types.JID{person}
	}

	group, err := c.created(c.groups.CreateGroup(ctx, request))
	if err != nil {
		return messaging.NewPlace{}, err
	}

	return c.handOver(ctx, group, person, group.Participants)
}

// CreateCommunity starts a WhatsApp community, which comes with its
// announcement group and a group called General.
func (c *Client) CreateCommunity(ctx context.Context, founder messaging.Address, name string) (messaging.NewPlace, error) {
	person, err := parseJID(founder)
	if err != nil {
		return messaging.NewPlace{}, err
	}

	community, err := c.created(c.groups.CreateCommunity(ctx, name))
	if err != nil {
		return messaging.NewPlace{}, err
	}

	var members []types.GroupParticipant
	if !c.isOwn(person) {
		members = c.addToCommunity(ctx, community.JID, person)
	}

	return c.handOver(ctx, community, person, members)
}

// CreateBroadcast starts a WhatsApp channel. The bot may post in it without it
// being listed in KeyChannels.
func (c *Client) CreateBroadcast(ctx context.Context, name string) (messaging.NewPlace, error) {
	channel, err := c.newsletters.CreateNewsletter(ctx, whatsmeow.CreateNewsletterParams{Name: name})
	if err != nil {
		return messaging.NewPlace{}, fmt.Errorf("create channel: %w", err)
	}

	err = c.made.addChannel(ctx, channel.ThreadMeta.InviteCode)
	if err != nil {
		return messaging.NewPlace{}, err
	}

	return messaging.NewPlace{
		Entity: messaging.Entity{Address: address(channel.ID), Name: name, Mention: name},
		Link:   whatsmeow.NewsletterLinkPrefix + channel.ThreadMeta.InviteCode,
	}, nil
}

// created takes WhatsApp's answer to a request for a group or a community.
func (c *Client) created(group *types.GroupInfo, err error) (*types.GroupInfo, error) {
	switch {
	case errors.Is(err, whatsmeow.ErrIQNotAcceptable):
		return nil, messaging.Refuse("WhatsApp doesn't take that name. Try a shorter one.")
	case errors.Is(err, whatsmeow.ErrIQForbidden), errors.Is(err, whatsmeow.ErrIQNotAuthorized):
		return nil, messaging.Deny("WhatsApp didn't let me do that. I need to be an admin of the community.")
	case err != nil:
		return nil, fmt.Errorf("create group: %w", err)
	}

	c.places.outdate()

	return group, nil
}

// addToCommunity adds person to the announcement group, which is how someone
// enters a community. It returns WhatsApp's answer, or nothing when it failed.
func (c *Client) addToCommunity(ctx context.Context, community, person types.JID) []types.GroupParticipant {
	group, ok := c.announcements(ctx, community)
	if !ok {
		c.log.WarnContext(ctx, "a new community has no announcement group yet", "community", community)

		return nil
	}

	added, err := c.groups.UpdateGroupParticipants(
		ctx, group, []types.JID{person}, whatsmeow.ParticipantChangeAdd)
	if err != nil {
		c.log.WarnContext(ctx, "add to a new community", "community", community, "user", person, "error", err)
	}

	return added
}

// handOver makes person an admin of a place that was just made, or promises to
// when they enter if they are not among members.
func (c *Client) handOver(
	ctx context.Context, group *types.GroupInfo, person types.JID, members []types.GroupParticipant,
) (messaging.NewPlace, error) {
	place := messaging.NewPlace{
		Entity: messaging.Entity{Address: address(group.JID), Name: group.Name, Mention: group.Name},
	}

	if !c.isOwn(person) && !c.promoteAmong(ctx, group.JID, person, members) {
		err := c.made.promise(ctx, group.JID, address(person))
		if err != nil {
			return messaging.NewPlace{}, err
		}

		place.Pending = true
	}

	link, err := c.groups.GetGroupInviteLink(ctx, group.JID, false)
	if err != nil {
		// The place exists, so a missing link must not look like a failure.
		c.log.WarnContext(ctx, "read the link of a new group", "group", group.JID, "error", err)
	}

	place.Link = link

	return place, nil
}

// promoteAmong reports whether person was one of members and is now an admin.
func (c *Client) promoteAmong(
	ctx context.Context, group, person types.JID, members []types.GroupParticipant,
) bool {
	for i := range members {
		member := &members[i]
		if member.Error == 0 && (member.JID == person || member.PhoneNumber == person || member.LID == person) {
			return c.promote(ctx, group, member.JID)
		}
	}

	return false
}

func (c *Client) promote(ctx context.Context, group, member types.JID) bool {
	code, err := c.change(ctx, group, member, whatsmeow.ParticipantChangePromote)
	if err != nil || code != 0 {
		c.log.WarnContext(ctx, "make an admin", "group", group, "user", member, "code", code, "error", err)

		return false
	}

	return true
}

// keepPromises makes the people who enter a place the bot made for them its
// admins.
func (c *Client) keepPromises(ctx context.Context, change *events.GroupInfo) {
	if len(change.Join) == 0 {
		return
	}

	site, _ := c.place(ctx, change.JID)

	for _, member := range change.Join {
		user := c.phoneUser(ctx, address(member))

		chats, err := c.made.promised(ctx, user, change.JID, site.community)
		if err != nil {
			c.log.ErrorContext(ctx, "read promises", "error", err)

			return
		}

		for _, chat := range chats {
			if !c.promote(ctx, chat, member) {
				continue
			}

			err = c.made.keep(ctx, chat, user)
			if err != nil {
				c.log.ErrorContext(ctx, "keep a promise", "error", err)
			}
		}
	}
}
