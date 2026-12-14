package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/totallynotdavid/botkit/internal/bot"
)

var _ bot.Community = (*Client)(nil)

// mentionPattern matches how WhatsApp writes a mention in a message's text: the
// user part of the member's JID.
var mentionPattern = regexp.MustCompile(`@(\d+)`)

// joinedFromCommunity is the JoinReason of a member of a community who enters
// one more of its groups.
const joinedFromCommunity = "linked_group_join"

// FindMember takes a mention, a phone number or a JID.
func (c *Client) FindMember(ctx context.Context, community bot.Address, ref string) (bot.Entity, error) {
	info, err := c.group(ctx, community)
	if err != nil {
		return bot.Entity{}, err
	}

	member, found, err := c.member(ctx, info, c.named(ctx, ref))
	if err != nil {
		return bot.Entity{}, err
	}

	if !found {
		return bot.Entity{}, bot.Refuse(
			"I can't find %s in this %s. Mention them or write their phone number.", ref, kind(info),
		)
	}

	return c.entity(ctx, member), nil
}

// Authorize lets the admins of the community, or of a group in none, use the
// bot. An admin of only one group of a community is not one of the community.
// WhatsApp has no finer permissions, and no admin outranks another for the bot.
func (c *Client) Authorize(
	ctx context.Context, community, actor bot.Address, action bot.Action, target bot.Address,
) error {
	info, err := c.group(ctx, community)
	if err != nil {
		return err
	}

	if !c.admin(ctx, info, actor) {
		return bot.Deny("You need to be an admin of this %s to do that.", kind(info))
	}

	switch action {
	case bot.ManageCommunity, bot.InvitePeople:
		return nil
	case bot.ArrangeChats:
		return c.takesGroups(info)
	case bot.WarnMember:
		return c.ordinary(ctx, info, target)
	case bot.KickMember:
		err = c.needsAdmin(info)
		if err != nil {
			return err
		}

		return c.ordinary(ctx, info, target)
	case bot.GrantRole, bot.TimeOutMember, bot.JoinCall:
		return bot.Refuse("WhatsApp groups don't have that.")
	default:
		return bot.Deny("I don't know how to allow that.")
	}
}

// takesGroups refuses a group in no community, which cannot hold others.
func (c *Client) takesGroups(info *types.GroupInfo) error {
	if !info.IsParent {
		return bot.Refuse("This group is in no community. Only a community can have more groups.")
	}

	return c.needsAdmin(info)
}

// needsAdmin refuses what WhatsApp lets only an admin's account do.
func (c *Client) needsAdmin(info *types.GroupInfo) error {
	if !c.adminOf(info) {
		return bot.Deny("I need to be an admin of this %s to do that.", kind(info))
	}

	return nil
}

// ordinary refuses a target who is an admin or no longer a member.
func (c *Client) ordinary(ctx context.Context, info *types.GroupInfo, target bot.Address) error {
	member, found, err := c.member(ctx, info, c.sender(ctx, target))

	switch {
	case err != nil:
		return err
	case !found:
		return errLeft(info)
	case isAdmin(member):
		return bot.Deny("I can't do that to an admin of the %s.", kind(info))
	default:
		return nil
	}
}

// Kick removes member from the group, or from every group of the community.
// WhatsApp keeps no reason.
func (c *Client) Kick(ctx context.Context, community, user bot.Address, _ string) error {
	info, err := c.group(ctx, community)
	if err != nil {
		return err
	}

	member, found, err := c.member(ctx, info, c.sender(ctx, user))
	if err != nil {
		return err
	}

	if !found {
		return errLeft(info)
	}

	code, err := c.remove(ctx, info, member.JID)
	if errors.Is(err, whatsmeow.ErrIQForbidden) || errors.Is(err, whatsmeow.ErrIQNotAuthorized) {
		return bot.Deny("WhatsApp didn't let me remove them. I need to be an admin of this %s.", kind(info))
	}

	if err != nil {
		return fmt.Errorf("remove %s from %s: %w", user, community, err)
	}

	if code != 0 {
		return bot.Deny("WhatsApp didn't let me remove them (error %d).", code)
	}

	c.roster.forget()

	return nil
}

// FindAnnouncements returns the group that WhatsApp adds every member of a
// community to, or the group itself when it is in none.
func (c *Client) FindAnnouncements(ctx context.Context, community bot.Address) (bot.Entity, error) {
	info, err := c.group(ctx, community)
	if err != nil {
		return bot.Entity{}, err
	}

	// Only admins of a community write in its announcement group. A group can be
	// set to the same.
	if (info.IsParent || info.IsAnnounce) && !c.adminOf(info) {
		return bot.Entity{}, bot.Deny("Only admins write announcements here. Make me one first.")
	}

	if !info.IsParent {
		return bot.Entity{Address: community, Name: info.Name, Mention: "this group"}, nil
	}

	group, ok := c.announcements(ctx, info.JID)
	if !ok {
		return bot.Entity{}, bot.Refuse(
			"I can't find the announcement group of this community right now. Try again in a minute.")
	}

	return bot.Entity{Address: address(group), Name: info.Name, Mention: "the announcement group"}, nil
}

// CommunityName returns the subject of the community, or of the group when it is
// in none.
func (c *Client) CommunityName(ctx context.Context, community bot.Address) (string, error) {
	info, err := c.group(ctx, community)
	if err != nil {
		return "", err
	}

	return info.Name, nil
}

// remove returns the error code WhatsApp gave for member, or 0.
func (c *Client) remove(ctx context.Context, info *types.GroupInfo, member types.JID) (int, error) {
	if info.IsParent {
		code, err := c.groups.RemoveFromCommunity(ctx, info.JID, member)
		if err != nil {
			return 0, fmt.Errorf("community: %w", err)
		}

		return code, nil
	}

	return c.change(ctx, info.JID, member, whatsmeow.ParticipantChangeRemove)
}

// change returns the error code WhatsApp gave for member, or 0.
func (c *Client) change(
	ctx context.Context, group, member types.JID, change whatsmeow.ParticipantChange,
) (int, error) {
	changed, err := c.groups.UpdateGroupParticipants(ctx, group, []types.JID{member}, change)
	if err != nil {
		return 0, fmt.Errorf("group: %w", err)
	}

	for i := range changed {
		if changed[i].Error != 0 {
			return changed[i].Error, nil
		}
	}

	return 0, nil
}

func errLeft(info *types.GroupInfo) error {
	return bot.Refuse("They are no longer in this %s.", kind(info))
}

// kind is what people call info.
func kind(info *types.GroupInfo) string {
	if info.IsParent {
		return "community"
	}

	return "group"
}

// group reads a community or a group in none.
func (c *Client) group(ctx context.Context, community bot.Address) (*types.GroupInfo, error) {
	jid, err := parseJID(community)
	if err != nil {
		return nil, err
	}

	if jid.Server != types.GroupServer {
		return nil, fmt.Errorf("%s: %w", community, bot.ErrNoCommunity)
	}

	info, err := c.groups.GetGroupInfo(ctx, jid)
	if errors.Is(err, whatsmeow.ErrNotInGroup) || errors.Is(err, whatsmeow.ErrGroupNotFound) {
		return nil, bot.Refuse("I am not in that group.")
	}

	if err != nil {
		return nil, readError("group", jid, err)
	}

	return info, nil
}

// memberUser is the Message.User of what member writes.
func (c *Client) memberUser(ctx context.Context, member *types.GroupParticipant) bot.Address {
	if !member.PhoneNumber.IsEmpty() {
		return address(member.PhoneNumber)
	}

	return c.phoneUser(ctx, address(member.JID))
}

func (c *Client) entity(ctx context.Context, member *types.GroupParticipant) bot.Entity {
	user := c.memberUser(ctx, member)

	return bot.Entity{Address: user, Name: c.name(ctx, user, member.JID), Mention: mention(member.JID)}
}

// name returns what the account knows a person by, or their number.
func (c *Client) name(ctx context.Context, user bot.Address, jid types.JID) string {
	phone, err := parseJID(user)
	if err != nil {
		phone = jid
	}

	// An unpaired device has no contacts.
	if contacts := c.wa.Store.Contacts; contacts != nil {
		for _, known := range []types.JID{phone, jid} {
			contact, contactErr := contacts.GetContact(ctx, known.ToNonAD())
			if contactErr != nil {
				c.log.WarnContext(ctx, "look up contact", "jid", known, "error", contactErr)

				break
			}

			if contact.PushName != "" {
				return contact.PushName
			}
		}
	}

	if phone.Server == types.DefaultUserServer {
		return "+" + phone.User
	}

	return phone.User
}

// joins reports the people change added to a group, which is the lobby: WhatsApp
// announces members in it. A community's announcement group is no lobby, because
// a greeting there would notify everyone.
func (c *Client) joins(ctx context.Context, change *events.GroupInfo) []bot.MemberJoined {
	if len(change.Join) == 0 {
		return nil
	}

	site, ok := c.place(ctx, change.JID)
	if !ok {
		return nil
	}

	var lobby bot.Address

	if !site.parent && !site.announcements {
		if change.JoinReason == joinedFromCommunity {
			return nil
		}

		lobby = address(change.JID)
	}

	joined := make([]bot.MemberJoined, 0, len(change.Join))

	for _, jid := range change.Join {
		if c.isOwn(jid) {
			continue
		}

		user := c.phoneUser(ctx, address(jid))
		joined = append(joined, bot.MemberJoined{
			Community: address(site.community),
			Lobby:     lobby,
			User:      user,
			Name:      c.name(ctx, user, jid),
			Mention:   mention(jid),
		})
	}

	return joined
}

// textMessage builds the message for text. A mention in a group is only a link,
// and only notifies, when the message lists the member's JID.
func (c *Client) textMessage(ctx context.Context, recipient types.JID, text string) *waE2E.Message {
	plain := &waE2E.Message{Conversation: new(text)}

	written := mentionPattern.FindAllStringSubmatch(text, -1)
	if recipient.Server != types.GroupServer || len(written) == 0 {
		return plain
	}

	info, err := c.groups.GetGroupInfo(ctx, recipient)
	if err != nil {
		c.log.WarnContext(ctx, "send without mentions", "group", recipient, "error", err)

		return plain
	}

	members := make(map[string]string, len(info.Participants))
	for i := range info.Participants {
		member := info.Participants[i].JID
		members[member.User] = member.ToNonAD().String()
	}

	var mentioned []string

	for _, match := range written {
		if jid, ok := members[match[1]]; ok {
			mentioned = append(mentioned, jid)

			delete(members, match[1])
		}
	}

	if len(mentioned) == 0 {
		return plain
	}

	return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text:        new(text),
		ContextInfo: &waE2E.ContextInfo{MentionedJID: mentioned},
	}}
}

func (c *Client) adminOf(info *types.GroupInfo) bool {
	for i := range info.Participants {
		member := &info.Participants[i]
		if isAdmin(member) && (c.isOwn(member.JID) || c.isOwn(member.PhoneNumber) || c.isOwn(member.LID)) {
			return true
		}
	}

	return false
}

// isOwn reports whether jid is the bot's account, which has a phone number and a
// LID.
func (c *Client) isOwn(jid types.JID) bool {
	if jid.IsEmpty() {
		return false
	}

	user := jid.ToNonAD()

	return user == c.wa.Store.GetJID().ToNonAD() || user == c.wa.Store.GetLID().ToNonAD()
}

func isAdmin(member *types.GroupParticipant) bool { return member.IsAdmin || member.IsSuperAdmin }

func mention(jid types.JID) string { return "@" + jid.User }

func address(jid types.JID) bot.Address {
	if jid.IsEmpty() {
		return ""
	}

	return bot.Address(jid.ToNonAD().String())
}
