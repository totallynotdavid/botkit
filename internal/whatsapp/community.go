package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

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

// groups is the part of whatsmeow.Client that reads and changes groups.
type groups interface {
	GetGroupInfo(ctx context.Context, group types.JID) (*types.GroupInfo, error)
	UpdateGroupParticipants(
		ctx context.Context, group types.JID, members []types.JID, change whatsmeow.ParticipantChange,
	) ([]types.GroupParticipant, error)
}

// FindMember takes a mention, a phone number or a JID.
func (c *Client) FindMember(ctx context.Context, community bot.Address, ref string) (bot.Entity, error) {
	info, err := c.group(ctx, community)
	if err != nil {
		return bot.Entity{}, err
	}

	wanted := strings.TrimLeft(ref, "@+")

	for i := range info.Participants {
		member := &info.Participants[i]

		for _, known := range []types.JID{member.JID, member.PhoneNumber, member.LID} {
			if !known.IsEmpty() && (wanted == known.User || wanted == known.ToNonAD().String()) {
				return c.entity(ctx, member), nil
			}
		}
	}

	return bot.Entity{}, bot.Refuse("I can't find %s in this group. Mention them or write their phone number.", ref)
}

// Authorize lets the group's admins use the bot. WhatsApp has no finer
// permissions, and no admin outranks another for the bot.
func (c *Client) Authorize(
	ctx context.Context, community, actor bot.Address, action bot.Action, target bot.Address,
) error {
	info, err := c.group(ctx, community)
	if err != nil {
		return err
	}

	user := c.participant(ctx, info, actor)
	if user == nil || !isAdmin(user) {
		return bot.Deny("You need to be an admin of this group to do that.")
	}

	switch action {
	case bot.ManageCommunity:
		return nil
	case bot.WarnMember:
		return c.ordinary(ctx, info, target)
	case bot.KickMember:
		if !c.adminOf(info) {
			return bot.Deny("I need to be an admin of this group to do that.")
		}

		return c.ordinary(ctx, info, target)
	case bot.GrantRole, bot.TimeOutMember:
		return bot.Refuse("WhatsApp groups don't have that.")
	default:
		return bot.Deny("I don't know how to allow that.")
	}
}

// ordinary refuses a target who is an admin or no longer in the group.
func (c *Client) ordinary(ctx context.Context, info *types.GroupInfo, target bot.Address) error {
	member := c.participant(ctx, info, target)

	switch {
	case member == nil:
		return errLeft()
	case isAdmin(member):
		return bot.Deny("I can't do that to an admin of the group.")
	default:
		return nil
	}
}

// Kick removes member from the group. WhatsApp keeps no reason.
func (c *Client) Kick(ctx context.Context, community, member bot.Address, _ string) error {
	info, err := c.group(ctx, community)
	if err != nil {
		return err
	}

	found := c.participant(ctx, info, member)
	if found == nil {
		return errLeft()
	}

	changed, err := c.groups.UpdateGroupParticipants(
		ctx, info.JID, []types.JID{found.JID}, whatsmeow.ParticipantChangeRemove,
	)
	if errors.Is(err, whatsmeow.ErrIQForbidden) || errors.Is(err, whatsmeow.ErrIQNotAuthorized) {
		return bot.Deny("WhatsApp didn't let me remove them. I need to be an admin of this group.")
	}

	if err != nil {
		return fmt.Errorf("remove %s from %s: %w", member, community, err)
	}

	for i := range changed {
		if code := changed[i].Error; code != 0 {
			return bot.Deny("WhatsApp didn't let me remove them (error %d).", code)
		}
	}

	return nil
}

func errLeft() error { return bot.Refuse("They are no longer in this group.") }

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
		return nil, fmt.Errorf("read group %s: %w", community, err)
	}

	return info, nil
}

// participant finds the member whose messages carry user as Message.User, or
// nil.
func (c *Client) participant(
	ctx context.Context, info *types.GroupInfo, user bot.Address,
) *types.GroupParticipant {
	if user == "" {
		return nil
	}

	for i := range info.Participants {
		member := &info.Participants[i]
		if c.memberUser(ctx, member) == user || address(member.LID) == user {
			return member
		}
	}

	return nil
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

// joins reports the people change added to a group. The group is its own lobby:
// WhatsApp announces members in it.
func (c *Client) joins(ctx context.Context, change *events.GroupInfo) []bot.MemberJoined {
	joined := make([]bot.MemberJoined, 0, len(change.Join))
	group := address(change.JID)

	for _, jid := range change.Join {
		if c.isOwn(jid) {
			continue
		}

		user := c.phoneUser(ctx, address(jid))
		joined = append(joined, bot.MemberJoined{
			Community: group,
			Lobby:     group,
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
