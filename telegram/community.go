package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/risinghq/botkit/messaging"
)

const (
	inviteLasts = 7 * 24 * time.Hour

	// Telegram takes a restriction shorter or longer than these as one that never
	// ends. The shortest has some seconds to spare.
	shortestTimeOut = 40 * time.Second
	longestTimeOut  = 366 * 24 * time.Hour
)

// member is someone in a group and what they may do there.
type member struct {
	user  *models.User
	admin bool
	// writes is false for someone who was timed out.
	writes bool

	restricts, deletes, changesInfo, invites bool
}

func readMember(found *models.ChatMember) (member, bool) {
	switch {
	case found.Owner != nil:
		return member{
			user: found.Owner.User, admin: true, writes: true, restricts: true, deletes: true, changesInfo: true, invites: true,
		}, true
	case found.Administrator != nil:
		admin := found.Administrator

		return member{
			user: &admin.User, admin: true, writes: true,
			restricts: admin.CanRestrictMembers, deletes: admin.CanDeleteMessages, changesInfo: admin.CanChangeInfo, invites: admin.CanInviteUsers,
		}, true
	case found.Member != nil:
		return member{user: found.Member.User, writes: true}, true
	case found.Restricted != nil && found.Restricted.IsMember:
		return member{user: found.Restricted.User, writes: found.Restricted.CanSendMessages}, true
	default:
		return member{}, false
	}
}

// group is a group with the API that reaches it.
type group struct {
	api *telegram.Bot
	id  int64
	// self is the bot's own ID.
	self int64
}

func (c *Client) group(community messaging.Address) (group, error) {
	spot, err := c.groups.find(community)
	if err != nil {
		return group{}, err
	}

	if spot.chat > 0 {
		return group{}, fmt.Errorf("%w: %q is not a group", ErrInvalidAddress, community)
	}

	running := c.session.Load()
	if running == nil {
		return group{}, ErrNotConnected
	}

	return group{api: running.api, id: spot.chat, self: running.me.ID}, nil
}

// member returns false for someone who is not in the group.
func (g group) member(ctx context.Context, user int64) (member, bool, error) {
	found, err := retry(ctx, func() (*models.ChatMember, error) {
		return g.api.GetChatMember(ctx, &telegram.GetChatMemberParams{ChatID: g.id, UserID: user})
	})
	// Telegram has several texts for a person it does not find in a group.
	if errors.Is(err, telegram.ErrorBadRequest) && !strings.Contains(err.Error(), "chat not found") {
		return member{}, false, nil
	}

	if err != nil {
		return member{}, false, fmt.Errorf("look up %d in %d: %w", user, g.id, err)
	}

	read, ok := readMember(found)

	return read, ok, nil
}

func (g group) chat(ctx context.Context) (*models.ChatFullInfo, error) {
	chat, err := retry(ctx, func() (*models.ChatFullInfo, error) {
		return g.api.GetChat(ctx, &telegram.GetChatParams{ChatID: g.id})
	})
	if err != nil {
		return nil, fmt.Errorf("look up group %d: %w", g.id, err)
	}

	return chat, nil
}

// FindMember finds who ref mentions. A username only leads to someone the bot
// has seen, because Telegram does not tell a bot whose it is.
func (c *Client) FindMember(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	where, err := c.group(community)
	if err != nil {
		return messaging.Entity{}, err
	}

	name := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(ref), addressSuffix), "@")

	user, err := strconv.ParseInt(name, 10, 64)
	byID := err == nil && user > 0

	if !byID {
		user, err = c.names.find(ctx, name)
		if err != nil {
			return messaging.Entity{}, err
		}
	}

	if user != 0 {
		found, isMember, err := where.member(ctx, user)
		if err != nil {
			return messaging.Entity{}, err
		}

		// A username can pass to someone else after the bot saw it.
		if isMember && (byID || strings.EqualFold(found.user.Username, name)) {
			return messaging.Entity{Address: address(user), Name: fullName(found.user), Mention: mention(found.user)}, nil
		}
	}

	return messaging.Entity{}, messaging.Refuse(
		"I can't find %s in this group. I only know the usernames of people who wrote or joined since I came.", ref)
}

// right is a permission of an admin.
type right struct {
	// name is what Telegram's apps call it.
	name string
	held func(member) bool
	// byBot is true when the bot itself does what the right allows.
	byBot bool
	// onMember is true when it is done to a member.
	onMember bool
}

// rightFor returns the right that action needs.
func rightFor(action messaging.Action) (right, error) {
	restricts := func(m member) bool { return m.restricts }

	switch action {
	case messaging.ManageCommunity:
		return right{name: "Change Group Info", held: func(m member) bool { return m.changesInfo }}, nil
	case messaging.InvitePeople:
		return right{name: "Invite Users via Link", held: func(m member) bool { return m.invites }, byBot: true}, nil
	case messaging.WarnMember:
		return right{name: "Ban Users", held: restricts, onMember: true}, nil
	case messaging.KickMember, messaging.BanMember, messaging.TimeOutMember:
		return right{name: "Ban Users", held: restricts, byBot: true, onMember: true}, nil
	case messaging.DeleteMessages:
		return right{name: "Delete Messages", held: func(m member) bool { return m.deletes }, byBot: true}, nil
	case messaging.GrantRole, messaging.ArrangeChats, messaging.JoinCall, messaging.SpeakInCall:
		return right{}, messaging.Refuse("Telegram groups don't have that.")
	default:
		return right{}, messaging.Deny("I don't know how to allow that.")
	}
}

// Authorize lets an admin with the right for action do it, to anyone but
// another admin. The bot needs the same right for what it does itself.
func (c *Client) Authorize(
	ctx context.Context, community, actor messaging.Address, action messaging.Action, target messaging.Address,
) error {
	where, err := c.group(community)
	if err != nil {
		return err
	}

	needed, err := rightFor(action)
	if err != nil {
		return err
	}

	err = where.allows(ctx, actor, needed)
	if err != nil {
		return err
	}

	if needed.byBot {
		self, found, err := where.member(ctx, where.self)
		if err != nil {
			return err
		}

		if !found || !needed.held(self) {
			return messaging.Deny("I need to be an admin of this group with the %q permission to do that.", needed.name)
		}
	}

	if needed.onMember {
		_, err = where.ordinary(ctx, target)
	}

	return err
}

// allows refuses an actor without the needed right.
func (g group) allows(ctx context.Context, actor messaging.Address, needed right) error {
	user, err := parseID(actor)
	if err != nil {
		return err
	}

	who, found, err := g.member(ctx, user)

	switch {
	case err != nil:
		return err
	case !found || !who.admin:
		return messaging.Deny("You need to be an admin of this group to do that.")
	case !needed.held(who):
		return messaging.Deny("You need the %q permission to do that.", needed.name)
	default:
		return nil
	}
}

// ordinary returns the ID of target, and refuses one who is an admin or left.
func (g group) ordinary(ctx context.Context, target messaging.Address) (int64, error) {
	user, err := parseID(target)
	if err != nil {
		return 0, err
	}

	who, found, err := g.member(ctx, user)

	switch {
	case err != nil:
		return 0, err
	case !found:
		return 0, messaging.Refuse("That member is no longer here.")
	case who.admin:
		return 0, messaging.Deny("I can't do that to an admin of the group.")
	default:
		return user, nil
	}
}

// Kick removes user from the group. They can come back. Telegram keeps no
// reason.
func (c *Client) Kick(ctx context.Context, community, user messaging.Address, _ string) error {
	where, err := c.group(community)
	if err != nil {
		return err
	}

	person, err := where.ordinary(ctx, user)
	if err != nil {
		return err
	}

	chat, err := where.chat(ctx)
	if err != nil {
		return err
	}

	_, err = retry(ctx, func() (bool, error) {
		// Lifting the ban of a member removes them without one. Only supergroups
		// have bans, so in other groups a ban is a removal.
		if chat.Type == models.ChatTypeSupergroup {
			return where.api.UnbanChatMember(ctx, &telegram.UnbanChatMemberParams{ChatID: where.id, UserID: person})
		}

		return where.api.BanChatMember(ctx, &telegram.BanChatMemberParams{ChatID: where.id, UserID: person})
	})
	if err != nil {
		return fmt.Errorf("remove %s from %s: %w", user, community, err)
	}

	return nil
}

// Ban removes user and keeps them out. A basic group has no bans, so there it
// is a removal.
func (c *Client) Ban(ctx context.Context, community, user messaging.Address, _ string) error {
	where, err := c.group(community)
	if err != nil {
		return err
	}

	person, err := where.ordinary(ctx, user)
	if err != nil {
		return err
	}

	_, err = retry(ctx, func() (bool, error) {
		return where.api.BanChatMember(ctx, &telegram.BanChatMemberParams{ChatID: where.id, UserID: person})
	})
	if err != nil {
		return fmt.Errorf("ban %s from %s: %w", user, community, err)
	}

	return nil
}

func (c *Client) Unban(ctx context.Context, community, user messaging.Address) error {
	where, err := c.group(community)
	if err != nil {
		return err
	}

	person, err := parseID(user)
	if err != nil {
		return err
	}

	_, err = retry(ctx, func() (bool, error) {
		return where.api.UnbanChatMember(ctx, &telegram.UnbanChatMemberParams{
			ChatID: where.id, UserID: person, OnlyIfBanned: true,
		})
	})
	if err != nil {
		return fmt.Errorf("unban %s in %s: %w", user, community, err)
	}

	return nil
}

// TimeOut stops user from writing until a time. The zero time lifts it.
func (c *Client) TimeOut(
	ctx context.Context, community, user messaging.Address, until time.Time, _ string,
) error {
	where, err := c.group(community)
	if err != nil {
		return err
	}

	person, err := where.ordinary(ctx, user)
	if err != nil {
		return err
	}

	chat, err := where.chat(ctx)
	if err != nil {
		return err
	}

	if chat.Type != models.ChatTypeSupergroup {
		return messaging.Refuse("Telegram can't time out people in a basic group. " +
			"Turning on the chat history for new members makes this a supergroup.")
	}

	params := &telegram.RestrictChatMemberParams{ChatID: where.id, UserID: person, Permissions: everything()}

	if !until.IsZero() {
		if time.Until(until) > longestTimeOut {
			return messaging.Refuse("Telegram times out people for up to 366 days.")
		}

		if time.Until(until) < shortestTimeOut {
			until = time.Now().Add(shortestTimeOut)
		}

		params.Permissions, params.UntilDate = &models.ChatPermissions{}, int(until.Unix())
	}

	_, err = retry(ctx, func() (bool, error) { return where.api.RestrictChatMember(ctx, params) })
	if err != nil {
		return fmt.Errorf("time out %s in %s: %w", user, community, err)
	}

	return nil
}

// everything lifts the limits of one member. Those of the whole group stay.
func everything() *models.ChatPermissions {
	return &models.ChatPermissions{
		CanSendMessages: true, CanSendAudios: true, CanSendDocuments: true, CanSendPhotos: true,
		CanSendVideos: true, CanSendVideoNotes: true, CanSendVoiceNotes: true, CanSendPolls: true,
		CanSendOtherMessages: true, CanAddWebPagePreviews: true, CanChangeInfo: true, CanInviteUsers: true,
		CanPinMessages: true, CanManageTopics: true,
	}
}

// Invite makes a link to the group. Its topics have none of their own.
func (c *Client) Invite(ctx context.Context, community, _ messaging.Address) (messaging.Invite, error) {
	where, err := c.group(community)
	if err != nil {
		return messaging.Invite{}, err
	}

	link, err := retry(ctx, func() (*models.ChatInviteLink, error) {
		return where.api.CreateChatInviteLink(ctx, &telegram.CreateChatInviteLinkParams{
			ChatID: where.id, ExpireDate: int(time.Now().Add(inviteLasts).Unix()),
		})
	})
	if errors.Is(err, telegram.ErrorBadRequest) || errors.Is(err, telegram.ErrorForbidden) {
		return messaging.Invite{}, messaging.Deny(
			"Telegram gives that link only to admins who can invite people. Make me one first.")
	}

	if err != nil {
		return messaging.Invite{}, fmt.Errorf("make a link to %s: %w", community, err)
	}

	return messaging.Invite{Link: link.InviteLink, Lasts: inviteLasts}, nil
}

// FindAnnouncements returns the group itself, where the bot must be able to
// write.
func (c *Client) FindAnnouncements(ctx context.Context, community messaging.Address) (messaging.Entity, error) {
	where, err := c.group(community)
	if err != nil {
		return messaging.Entity{}, err
	}

	chat, err := where.chat(ctx)
	if err != nil {
		return messaging.Entity{}, err
	}

	self, found, err := where.member(ctx, where.self)
	if err != nil {
		return messaging.Entity{}, err
	}

	closed := chat.Permissions != nil && !chat.Permissions.CanSendMessages && !self.admin
	if !found || !self.writes || closed {
		return messaging.Entity{}, messaging.Deny("I can't write in this group. Make me an admin first.")
	}

	return messaging.Entity{
		Address: c.groups.address(place{chat: where.id}), Name: chat.Title, Mention: "this group",
	}, nil
}

// CommunityName returns the title of the group.
func (c *Client) CommunityName(ctx context.Context, community messaging.Address) (string, error) {
	where, err := c.group(community)
	if err != nil {
		return "", err
	}

	chat, err := where.chat(ctx)
	if err != nil {
		return "", err
	}

	return chat.Title, nil
}
