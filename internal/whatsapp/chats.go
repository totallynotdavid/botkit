package whatsapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/messaging"
)

var (
	_ messaging.Channels   = (*Client)(nil)
	_ messaging.ChatLinker = (*Client)(nil)
	_ messaging.Invites    = (*Client)(nil)
)

// ListChannels returns the groups of a community, or the group itself when it
// is in none. The announcement group comes first and the others by name, because
// WhatsApp gives them in a different order each time.
func (c *Client) ListChannels(ctx context.Context, community messaging.Address) ([]messaging.Entity, error) {
	groups, err := c.groupsOf(ctx, community)
	if err != nil {
		return nil, err
	}

	slices.SortFunc(groups, func(one, other *types.GroupInfo) int {
		switch {
		case one.IsDefaultSubGroup:
			return -1
		case other.IsDefaultSubGroup:
			return 1
		default:
			return cmp.Or(
				strings.Compare(strings.ToLower(one.Name), strings.ToLower(other.Name)),
				strings.Compare(one.JID.User, other.JID.User))
		}
	})

	chats := make([]messaging.Entity, 0, len(groups))
	for _, group := range groups {
		chats = append(chats, chat(group))
	}

	return chats, nil
}

// FindChannel takes a group's name or JID.
func (c *Client) FindChannel(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	groups, err := c.groupsOf(ctx, community)
	if err != nil {
		return messaging.Entity{}, err
	}

	group, err := oneCalled(groups, ref)
	if err != nil {
		return messaging.Entity{}, err
	}

	if group == nil {
		return messaging.Entity{}, messaging.Refuse("I can't find the group %s here. `places` lists those I am in.", ref)
	}

	if group.IsAnnounce && !c.adminOf(group) {
		return messaging.Entity{}, messaging.Deny("Only admins write in %s. Make me one first.", chat(group).Mention)
	}

	return chat(group), nil
}

// Invite returns the link of a group, or of the community. It works until an
// admin resets it.
func (c *Client) Invite(ctx context.Context, _, chat messaging.Address) (messaging.Invite, error) {
	group, err := parseJID(chat)
	if err != nil {
		return messaging.Invite{}, err
	}

	link, err := c.groups.GetGroupInviteLink(ctx, group, false)

	switch {
	case errors.Is(err, whatsmeow.ErrGroupInviteLinkUnauthorized):
		return messaging.Invite{}, messaging.Deny("WhatsApp gives that link only to admins. Make me one first.")
	case err != nil:
		return messaging.Invite{}, readError("the link of", group, err)
	}

	return messaging.Invite{Link: link}, nil
}

// LinkChat puts a group that is in no community into this one.
func (c *Client) LinkChat(
	ctx context.Context, community, actor messaging.Address, ref string,
) (messaging.Entity, error) {
	parent, err := parseJID(community)
	if err != nil {
		return messaging.Entity{}, err
	}

	joined, err := c.joined(ctx)
	if err != nil {
		return messaging.Entity{}, err
	}

	var theirs []*types.GroupInfo

	for _, group := range joined {
		if !group.IsParent && group.LinkedParentJID.IsEmpty() && c.admin(ctx, group, actor) {
			theirs = append(theirs, group)
		}
	}

	group, err := oneCalled(theirs, ref)
	if err != nil {
		return messaging.Entity{}, err
	}

	if group == nil {
		return messaging.Entity{}, messaging.Refuse(
			"I can't find a group called %s that you are an admin of. Add me to it. It must be in no community yet.", ref)
	}

	if !c.adminOf(group) {
		return messaging.Entity{}, messaging.Deny("I need to be an admin of %s to do that.", group.Name)
	}

	return chat(group), c.move(ctx, group.JID, parent, c.groups.LinkGroup(ctx, parent, group.JID))
}

// UnlinkChat takes a group out of the community. WhatsApp keeps the group and
// its members.
func (c *Client) UnlinkChat(ctx context.Context, community, chat messaging.Address) error {
	parent, err := parseJID(community)
	if err != nil {
		return err
	}

	group, err := parseJID(chat)
	if err != nil {
		return err
	}

	if at, _ := c.place(ctx, group); at.announcements {
		return messaging.Refuse("A community always keeps its announcement group.")
	}

	return c.move(ctx, group, types.EmptyJID, c.groups.UnlinkGroup(ctx, parent, group))
}

// move checks that group is now in the community parent, or in none when parent
// is empty. whatsmeow returns the error of the request, but not the one WhatsApp
// gives for a single group.
func (c *Client) move(ctx context.Context, group, parent types.JID, err error) error {
	const refused = "WhatsApp didn't let me do that. I need to be an admin of the community and of the group."

	if errors.Is(err, whatsmeow.ErrIQForbidden) || errors.Is(err, whatsmeow.ErrIQNotAuthorized) {
		return messaging.Deny(refused)
	}

	if err != nil {
		return fmt.Errorf("move group %s: %w", group, err)
	}

	c.places.outdate()
	c.roster.forget()

	info, err := c.group(ctx, address(group))
	if err != nil {
		return err
	}

	if info.LinkedParentJID != parent {
		return messaging.Deny(refused)
	}

	return nil
}

// groupsOf returns the groups of community that the bot is in. A group in no
// community is its own only chat.
func (c *Client) groupsOf(ctx context.Context, community messaging.Address) ([]*types.GroupInfo, error) {
	jid, err := parseJID(community)
	if err != nil {
		return nil, err
	}

	joined, err := c.joined(ctx)
	if err != nil {
		return nil, err
	}

	var groups []*types.GroupInfo

	for _, group := range joined {
		if !group.IsParent && (group.LinkedParentJID == jid || group.JID == jid) {
			groups = append(groups, group)
		}
	}

	return groups, nil
}

// joined reads every group of the account, with the name it has now.
func (c *Client) joined(ctx context.Context) ([]*types.GroupInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	joined, err := c.groups.GetJoinedGroups(ctx)
	if err != nil {
		return nil, readError("the groups of", c.wa.Store.GetJID(), err)
	}

	return joined, nil
}

// oneCalled returns the group that ref names, or nil when there is none. It
// refuses a name that several share.
func oneCalled(groups []*types.GroupInfo, ref string) (*types.GroupInfo, error) {
	var found *types.GroupInfo

	for _, group := range groups {
		if ref == group.JID.String() {
			return group, nil
		}

		if !isCalled(group.Name, ref) {
			continue
		}

		if found != nil {
			return nil, messaging.Refuse("There is more than one group called %s. Rename one of them first.", ref)
		}

		found = group
	}

	return found, nil
}

// isCalled also takes dashes for the spaces of name, because some commands read
// a place as one word.
func isCalled(name, ref string) bool {
	name = strings.Join(strings.Fields(name), " ")

	return ref != "" && (strings.EqualFold(name, ref) || strings.EqualFold(strings.ReplaceAll(name, " ", "-"), ref))
}

// chat describes a group. WhatsApp names an announcement group after its
// community, so its name alone would not say which one it is.
func chat(group *types.GroupInfo) messaging.Entity {
	mention := group.Name
	if group.IsDefaultSubGroup {
		mention = "the announcement group"
	}

	return messaging.Entity{Address: address(group.JID), Name: group.Name, Mention: mention}
}
