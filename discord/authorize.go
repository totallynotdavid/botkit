package discord

import (
	"context"
	"fmt"
	"math"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/messaging"
)

// rule is what Discord asks for an action.
type rule struct {
	permission api.Permissions
	// name is the permission as Discord's settings show it.
	name string
	// byBot is set when the bot makes the change in Discord, so it needs the
	// permission and the rank too.
	byBot bool
}

func ruleOf(action messaging.Action) (rule, bool) {
	switch action {
	case messaging.ManageCommunity:
		return rule{permission: api.PermissionManageGuild, name: "Manage Server"}, true
	case messaging.GrantRole:
		return rule{permission: api.PermissionManageRoles, name: "Manage Roles", byBot: true}, true
	case messaging.WarnMember, messaging.TimeOutMember, messaging.KickMember, messaging.BanMember:
		return moderationRule(action), true
	case messaging.DeleteMessages:
		return rule{permission: api.PermissionManageMessages, name: "Manage Messages", byBot: true}, true
	case messaging.ArrangeChats:
		return rule{permission: api.PermissionManageChannels, name: "Manage Channels", byBot: true}, true
	case messaging.InvitePeople:
		return createInvite(), true
	case messaging.JoinCall:
		return connect(), true
	case messaging.SpeakInCall:
		return speak(), true
	default:
		return rule{}, false
	}
}

// moderationRule is the rule of an action against a member.
func moderationRule(action messaging.Action) rule {
	if action == messaging.KickMember {
		return rule{permission: api.PermissionKickMembers, name: "Kick Members", byBot: true}
	}

	if action == messaging.BanMember {
		return rule{permission: api.PermissionBanMembers, name: "Ban Members", byBot: true}
	}

	// Discord keeps no warnings, so only a timeout needs the bot's rank.
	return rule{
		permission: api.PermissionModerateMembers, name: "Timeout Members",
		byBot: action == messaging.TimeOutMember,
	}
}

func (c *Client) Authorize(
	ctx context.Context, community, actor messaging.Address, action messaging.Action, target messaging.Address,
) error {
	server, err := c.guild(community)
	if err != nil {
		return err
	}

	needs, known := ruleOf(action)
	if !known {
		return messaging.Deny("I don't know how to allow that.")
	}

	user, err := server.member(ctx, actor)
	if err != nil {
		return err
	}

	if !server.allows(user, needs) {
		return messaging.Deny("You need the %s permission to do that.", needs.name)
	}

	// self stays empty when the bot itself changes nothing in Discord.
	var self api.Member

	if needs.byBot {
		self, err = server.member(ctx, address(server.client.ID()))
		if err != nil {
			return err
		}

		if !server.allows(self, needs) {
			// The angle brackets keep Discord from adding a preview.
			return messaging.Deny("I need the %s permission to do that. Someone with Manage Server can give it to me: <%s>",
				needs.name, addLink(server.client.ApplicationID, server.ID, server.needed))
		}
	}

	return server.mayTarget(ctx, user, self, action, target)
}

func (g guild) allows(member api.Member, needs rule) bool {
	return g.client.Caches.MemberPermissions(member).Has(needs.permission)
}

func viewChannel() rule { return rule{permission: api.PermissionViewChannel, name: "View Channel"} }

func sendMessages() rule { return rule{permission: api.PermissionSendMessages, name: "Send Messages"} }

func connect() rule { return rule{permission: api.PermissionConnect, name: "Connect", byBot: true} }

func speak() rule { return rule{permission: api.PermissionSpeak, name: "Speak", byBot: true} }

func createInvite() rule {
	return rule{permission: api.PermissionCreateInstantInvite, name: "Create Invite"}
}

// needs refuses when the bot lacks one of the permissions in channel.
func (g guild) needs(ctx context.Context, channel api.GuildChannel, permissions ...rule) error {
	self, err := g.member(ctx, address(g.client.ID()))
	if err != nil {
		return err
	}

	has := g.client.Caches.MemberPermissionsInChannel(channel, self)

	for _, needed := range permissions {
		if !has.Has(needed.permission) {
			return messaging.Deny("I need the %s permission in **%s** to do that.", needed.name, channel.Name())
		}
	}

	return nil
}

// mayTarget checks the ranks an action depends on.
func (g guild) mayTarget(
	ctx context.Context, actor, self api.Member, action messaging.Action, target messaging.Address,
) error {
	switch action {
	case messaging.GrantRole:
		return g.mayGrant(actor, self, target)
	case messaging.WarnMember, messaging.TimeOutMember, messaging.KickMember, messaging.BanMember:
		return g.mayModerate(ctx, actor, self, action, target)
	case messaging.InvitePeople:
		return g.mayInvite(actor, target)
	case messaging.ManageCommunity, messaging.DeleteMessages, messaging.ArrangeChats,
		messaging.JoinCall, messaging.SpeakInCall:
	}

	return nil
}

// mayGrant checks that the role is below the top role of both actor and self.
func (g guild) mayGrant(actor, self api.Member, target messaging.Address) error {
	id, err := parseID(target)
	if err != nil {
		return err
	}

	role, ok := g.client.Caches.Role(g.ID, id)

	switch {
	case !ok:
		return messaging.Refuse("That role no longer exists.")
	case role.Managed || role.ID == g.ID:
		return messaging.Refuse("Discord doesn't let anyone give the role %s.", role.Name)
	case !g.rank(actor).above(placeOf(role)):
		return messaging.Deny("The role %s is not below yours.", role.Name)
	case !g.rank(self).above(placeOf(role)):
		return messaging.Deny("The role %s is not below mine. Move my role up in the server's settings.", role.Name)
	default:
		return nil
	}
}

// mayModerate checks that actor outranks target, and self too when the bot acts
// on them in Discord.
func (g guild) mayModerate(
	ctx context.Context, actor, self api.Member, action messaging.Action, target messaging.Address,
) error {
	member, err := g.member(ctx, target)
	if err != nil {
		return err
	}

	name := member.EffectiveName()
	rank := g.rank(member)

	if !g.rank(actor).above(rank) {
		return messaging.Deny("You can't do that to %s. Their role is not below yours.", name)
	}

	if action == messaging.WarnMember {
		return nil
	}

	if !g.rank(self).above(rank) {
		return messaging.Deny("I can't do that to %s. Their role is not below mine.", name)
	}

	if action == messaging.TimeOutMember && g.client.Caches.MemberPermissions(member).Has(api.PermissionAdministrator) {
		return messaging.Refuse("Discord doesn't allow a timeout for %s, who is an administrator.", name)
	}

	return nil
}

func (g guild) member(ctx context.Context, user messaging.Address) (api.Member, error) {
	userID, err := parseID(user)
	if err != nil {
		return api.Member{}, err
	}

	member, err := g.client.Rest.GetMember(g.ID, userID, rest.WithCtx(ctx))
	if hasCode(err, rest.JSONErrorCodeUnknownMember, rest.JSONErrorCodeUnknownUser) {
		return api.Member{}, messaging.Refuse("That member is no longer here.")
	}

	if err != nil {
		return api.Member{}, fmt.Errorf("get member %s: %w", userID, err)
	}

	return *member, nil
}

// place is where a role stands in the server's order.
type place struct {
	position int
	role     snowflake.ID
}

func placeOf(role api.Role) place { return place{position: role.Position, role: role.ID} }

// above follows Discord's order: of two roles with the same position, the older
// one is higher. A new role takes the lowest position without moving the one
// already there, so a server can hold such a pair.
func (p place) above(other place) bool {
	if p.position != other.position {
		return p.position > other.position
	}

	return p.role < other.role
}

// rank is the place of the member's top role. The owner is above every role.
func (g guild) rank(member api.Member) place {
	if member.User.ID == g.OwnerID {
		return place{position: math.MaxInt}
	}

	// The role that everyone has carries the server's ID.
	top := place{role: g.ID}

	for _, id := range member.RoleIDs {
		role, ok := g.client.Caches.Role(g.ID, id)
		if ok && placeOf(role).above(top) {
			top = placeOf(role)
		}
	}

	return top
}
