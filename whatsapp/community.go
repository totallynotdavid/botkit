package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/risinghq/botkit/messaging"
)

var (
	_ messaging.Community = (*Client)(nil)
	_ messaging.Subgroups = (*Client)(nil)
)

// mentionPattern matches how WhatsApp writes a mention in a message's text: the
// user part of the member's JID.
var mentionPattern = regexp.MustCompile(`@(\d+)`)

// joinedFromCommunity is the JoinReason of a member of a community who enters
// one more of its groups.
const joinedFromCommunity = "linked_group_join"

// Subgroup returns chat, because every operation here also takes one group of a
// community.
func (*Client) Subgroup(chat messaging.Address) messaging.Address { return chat }

// FindMember takes a mention, a phone number or a JID.
func (c *Client) FindMember(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	info, err := c.group(ctx, community)
	if err != nil {
		return messaging.Entity{}, err
	}

	member, found, err := c.member(ctx, info, c.named(ctx, ref))
	if err != nil {
		return messaging.Entity{}, err
	}

	if !found {
		return messaging.Entity{}, messaging.Refuse(
			"I can't find %s in this %s. Mention them or write their phone number.", ref, kind(info),
		)
	}

	return c.entity(ctx, member), nil
}

// Authorize lets the admins of the community, or of a group in none, use the
// bot. An admin of only one group of a community is not one of the community.
// WhatsApp has no finer permissions, and no admin outranks another for the bot.
func (c *Client) Authorize(
	ctx context.Context, community, actor messaging.Address, action messaging.Action, target messaging.Address,
) error {
	info, err := c.group(ctx, community)
	if err != nil {
		return err
	}

	if !c.admin(ctx, info, actor) {
		return messaging.Deny("You need to be an admin of this %s to do that.", kind(info))
	}

	switch action {
	case messaging.ManageCommunity, messaging.InvitePeople:
		return nil
	case messaging.ArrangeChats:
		return c.takesGroups(info)
	case messaging.DeleteMessages:
		return c.needsAdmin(info)
	case messaging.WarnMember:
		return c.ordinary(ctx, info, target)
	case messaging.KickMember:
		return c.mayKick(ctx, info, target)
	case messaging.GrantRole, messaging.TimeOutMember, messaging.BanMember,
		messaging.JoinCall, messaging.SpeakInCall:
		return messaging.Refuse("WhatsApp groups don't have that.")
	default:
		return messaging.Deny("I don't know how to allow that.")
	}
}

// mayKick refuses unless the bot can remove target from info.
func (c *Client) mayKick(ctx context.Context, info *types.GroupInfo, target messaging.Address) error {
	err := c.needsAdmin(info)
	if err != nil {
		return err
	}

	return c.ordinary(ctx, info, target)
}

// takesGroups refuses a group in no community, which cannot hold others.
func (c *Client) takesGroups(info *types.GroupInfo) error {
	if !info.IsParent {
		return messaging.Refuse("This group is in no community. Only a community can have more groups.")
	}

	return c.needsAdmin(info)
}

// needsAdmin refuses what WhatsApp lets only an admin's account do.
func (c *Client) needsAdmin(info *types.GroupInfo) error {
	if !c.adminOf(info) {
		return messaging.Deny("I need to be an admin of this %s to do that.", kind(info))
	}

	return nil
}

// ordinary refuses a target who is an admin or no longer a member.
func (c *Client) ordinary(ctx context.Context, info *types.GroupInfo, target messaging.Address) error {
	member, found, err := c.member(ctx, info, c.sender(ctx, target))

	switch {
	case err != nil:
		return err
	case !found:
		return errLeft(info)
	case isAdmin(member):
		return messaging.Deny("I can't do that to an admin of the %s.", kind(info))
	default:
		return nil
	}
}

// Kick removes member from the group, or from every group of the community.
// WhatsApp keeps no reason.
func (c *Client) Kick(ctx context.Context, community, user messaging.Address, _ string) error {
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
		return messaging.Deny("WhatsApp didn't let me remove them. I need to be an admin of this %s.", kind(info))
	}

	if err != nil {
		return fmt.Errorf("remove %s from %s: %w", user, community, err)
	}

	if code != 0 {
		return messaging.Deny("WhatsApp didn't let me remove them (error %d).", code)
	}

	c.roster.forget()

	return nil
}

// FindAnnouncements returns the group that WhatsApp adds every member of a
// community to, or the group itself when it is in none.
func (c *Client) FindAnnouncements(ctx context.Context, community messaging.Address) (messaging.Entity, error) {
	info, err := c.group(ctx, community)
	if err != nil {
		return messaging.Entity{}, err
	}

	// Only admins of a community write in its announcement group. A group can be
	// set to the same.
	if (info.IsParent || info.IsAnnounce) && !c.adminOf(info) {
		return messaging.Entity{}, messaging.Deny("Only admins write announcements here. Make me one first.")
	}

	if !info.IsParent {
		return messaging.Entity{Address: community, Name: info.Name, Mention: "this group"}, nil
	}

	group, ok := c.announcements(ctx, info.JID)
	if !ok {
		return messaging.Entity{}, messaging.Refuse(
			"I can't find the announcement group of this community right now. Try again in a minute.")
	}

	return messaging.Entity{Address: address(group), Name: info.Name, Mention: "the announcement group"}, nil
}

// CommunityName returns the subject of the community, or of the group when it is
// in none.
func (c *Client) CommunityName(ctx context.Context, community messaging.Address) (string, error) {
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
	return messaging.Refuse("They are no longer in this %s.", kind(info))
}

// kind is what people call info.
func kind(info *types.GroupInfo) string {
	if info.IsParent {
		return "community"
	}

	return "group"
}

// group reads a community or a group in none.
func (c *Client) group(ctx context.Context, community messaging.Address) (*types.GroupInfo, error) {
	jid, err := parseJID(community)
	if err != nil {
		return nil, err
	}

	if jid.Server != types.GroupServer {
		return nil, fmt.Errorf("%s: %w", community, messaging.ErrNoCommunity)
	}

	info, err := c.groups.GetGroupInfo(ctx, jid)
	if errors.Is(err, whatsmeow.ErrNotInGroup) || errors.Is(err, whatsmeow.ErrGroupNotFound) {
		return nil, messaging.Refuse("I am not in that group.")
	}

	if err != nil {
		return nil, readError("group", jid, err)
	}

	return info, nil
}

// memberUser is the Message.User of what member writes.
func (c *Client) memberUser(ctx context.Context, member *types.GroupParticipant) messaging.Address {
	if !member.PhoneNumber.IsEmpty() {
		return address(member.PhoneNumber)
	}

	return c.phoneUser(ctx, address(member.JID))
}

func (c *Client) entity(ctx context.Context, member *types.GroupParticipant) messaging.Entity {
	user := c.memberUser(ctx, member)

	return messaging.Entity{Address: user, Name: c.name(ctx, user, member.JID), Mention: mention(member.JID)}
}

// name returns what the account knows a person by, or their number.
func (c *Client) name(ctx context.Context, user messaging.Address, jid types.JID) string {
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
func (c *Client) joins(ctx context.Context, change *events.GroupInfo) []messaging.MemberJoined {
	if len(change.Join) == 0 {
		return nil
	}

	site, ok := c.place(ctx, change.JID)
	if !ok {
		return nil
	}

	var lobby messaging.Address

	if !site.parent && !site.announcements {
		if change.JoinReason == joinedFromCommunity {
			return nil
		}

		lobby = address(change.JID)
	}

	joined := make([]messaging.MemberJoined, 0, len(change.Join))

	for _, jid := range change.Join {
		if c.isOwn(jid) {
			continue
		}

		user := c.phoneUser(ctx, address(jid))
		joined = append(joined, messaging.MemberJoined{
			Community: address(site.community),
			Lobby:     lobby,
			User:      user,
			Name:      c.name(ctx, user, jid),
			Mention:   mention(jid),
		})
	}

	return joined
}

// textMessage builds the message for text, which is Markdown. A mention in a group is only a link,
// and only notifies, when the message lists the member's JID. The members in notified are listed
// without a mention in the text, which notifies them too.
func (c *Client) textMessage(ctx context.Context, recipient types.JID, text string, notified ...types.JID) *waE2E.Message {
	text = format(text)

	var mentioned []string
	if recipient.Server == types.GroupServer {
		mentioned = c.mentioned(ctx, recipient, text)

		for _, member := range notified {
			if listed := member.ToNonAD().String(); !slices.Contains(mentioned, listed) {
				mentioned = append(mentioned, listed)
			}
		}
	}

	if len(mentioned) == 0 {
		return &waE2E.Message{Conversation: new(text)}
	}

	return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text:        new(text),
		ContextInfo: &waE2E.ContextInfo{MentionedJID: mentioned},
	}}
}

// mentioned returns the JIDs of the members of group that text mentions. For a
// moment after somebody joins, WhatsApp still answers with the members from
// before, so people who joined are looked up in the roster first.
func (c *Client) mentioned(ctx context.Context, group types.JID, text string) []string {
	var found, unknown []string

	for _, match := range mentionPattern.FindAllStringSubmatch(text, -1) {
		if jid, ok := c.roster.newcomer(match[1]); ok {
			found = append(found, jid.String())
		} else {
			unknown = append(unknown, match[1])
		}
	}

	if len(unknown) > 0 {
		info, err := c.groups.GetGroupInfo(ctx, group)
		if err != nil {
			c.log.WarnContext(ctx, "send without some mentions", "group", group, "error", err)

			info = &types.GroupInfo{}
		}

		for i := range info.Participants {
			if member := info.Participants[i].JID; slices.Contains(unknown, member.User) {
				found = append(found, member.ToNonAD().String())
			}
		}
	}

	slices.Sort(found)

	return slices.Compact(found)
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

func address(jid types.JID) messaging.Address {
	if jid.IsEmpty() {
		return ""
	}

	return messaging.Address(jid.ToNonAD().String())
}
