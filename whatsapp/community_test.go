package whatsapp_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/whatsapp"
)

const (
	adminPhone = "51900000002@s.whatsapp.net"
	// hiddenLID is a member whose phone number WhatsApp did not disclose.
	hiddenLID = "200000000000003@lid"
	// aliceMention is how a message in the group mentions Alice.
	aliceMention = "@200000000000001"
)

// groupServer is WhatsApp's side of one group that addresses members by LID, or
// of one community.
type groupServer struct {
	members []types.GroupParticipant
	// linked are the members of a community's groups. It is nil for a group.
	linked []types.JID
	// joined are the groups the account is in.
	joined []*types.GroupInfo
	// refusal is the error code a removal or an addition comes back with.
	refusal int
	// promoted lists each group and the member made its admin.
	promoted []string
	// deleted are the groups that no longer exist.
	deleted []types.JID
	// stuck makes WhatsApp leave a group where it is and report no error.
	stuck bool
	err   error
	// linkedErr is the error for linked alone, and linkedReads counts how often
	// it was asked for.
	linkedErr   error
	linkedReads int
}

func newGroup() *groupServer {
	return &groupServer{members: []types.GroupParticipant{
		{JID: jid("200000000000009@lid"), LID: jid("200000000000009@lid"), PhoneNumber: jid(ownPhone), IsAdmin: true},
		{JID: jid("200000000000002@lid"), LID: jid("200000000000002@lid"), PhoneNumber: jid(adminPhone), IsAdmin: true},
		{JID: jid(aliceLID), LID: jid(aliceLID), PhoneNumber: jid(alicePhone)},
		{JID: jid(hiddenLID), LID: jid(hiddenLID)},
	}}
}

func (g *groupServer) GetGroupInfo(_ context.Context, group types.JID) (*types.GroupInfo, error) {
	if g.err != nil {
		return nil, g.err
	}

	if slices.Contains(g.deleted, group) {
		return nil, whatsmeow.ErrGroupNotFound
	}

	info := &types.GroupInfo{JID: group, GroupParent: types.GroupParent{IsParent: g.linked != nil}}
	if at := g.joinedAt(group); at >= 0 {
		*info = *g.joined[at]
	}

	info.Participants = slices.Clone(g.members)

	return info, nil
}

func (g *groupServer) LinkGroup(_ context.Context, parent, child types.JID) error {
	if at := g.joinedAt(child); at >= 0 && !g.stuck {
		g.joined[at].LinkedParentJID = parent
	}

	return g.err
}

func (g *groupServer) UnlinkGroup(ctx context.Context, _, child types.JID) error {
	return g.LinkGroup(ctx, types.EmptyJID, child)
}

func (g *groupServer) GetJoinedGroups(context.Context) ([]*types.GroupInfo, error) {
	return g.joined, g.err
}

func (g *groupServer) GetLinkedGroupsParticipants(context.Context, types.JID) ([]types.JID, error) {
	g.linkedReads++

	return slices.Clone(g.linked), errors.Join(g.err, g.linkedErr)
}

func (g *groupServer) RemoveFromCommunity(_ context.Context, _, member types.JID) (int, error) {
	if g.linked == nil {
		return 0, whatsmeow.ErrIQBadRequest
	}

	if g.refusal == 0 {
		g.linked = slices.DeleteFunc(g.linked, func(linked types.JID) bool { return linked == member })
	}

	return g.refusal, nil
}

func (g *groupServer) UpdateGroupParticipants(
	_ context.Context, group types.JID, members []types.JID, change whatsmeow.ParticipantChange,
) ([]types.GroupParticipant, error) {
	if change == whatsmeow.ParticipantChangeAdd {
		return []types.GroupParticipant{g.added(members[0])}, nil
	}

	if change == whatsmeow.ParticipantChangePromote {
		g.promoted = append(g.promoted, group.String()+" "+members[0].String())

		return []types.GroupParticipant{{JID: members[0]}}, nil
	}

	if change != whatsmeow.ParticipantChangeRemove {
		return nil, whatsmeow.ErrIQBadRequest
	}

	if g.refusal == 0 {
		g.members = slices.DeleteFunc(g.members, func(member types.GroupParticipant) bool {
			return slices.Contains(members, member.JID)
		})
	}

	return []types.GroupParticipant{{JID: members[0], Error: g.refusal}}, nil
}

func (g *groupServer) CreateGroup(
	_ context.Context, request whatsmeow.ReqCreateGroup,
) (*types.GroupInfo, error) {
	const longest = 25
	if len(request.Name) > longest {
		return nil, whatsmeow.ErrIQNotAcceptable
	}

	group := &types.GroupInfo{
		JID: jid(newGroupJID), GroupName: types.GroupName{Name: request.Name},
		GroupLinkedParent: request.GroupLinkedParent, GroupAnnounce: request.GroupAnnounce,
	}
	for _, person := range request.Participants {
		group.Participants = append(group.Participants, g.added(person))
	}

	g.joined = append(g.joined, group)

	return group, nil
}

func (g *groupServer) CreateCommunity(_ context.Context, name string) (*types.GroupInfo, error) {
	community := &types.GroupInfo{
		JID: jid(newGroupJID), GroupName: types.GroupName{Name: name},
		GroupParent: types.GroupParent{IsParent: true},
	}

	linked := types.GroupLinkedParent{LinkedParentJID: community.JID}
	g.joined = append(g.joined, community,
		&types.GroupInfo{
			JID: jid(newNewsChat), GroupLinkedParent: linked,
			GroupIsDefaultSub: types.GroupIsDefaultSub{IsDefaultSubGroup: true},
		},
		&types.GroupInfo{JID: jid(generalChat), GroupLinkedParent: linked})

	return community, nil
}

func (g *groupServer) GetGroupInviteLink(context.Context, types.JID, bool) (string, error) {
	return inviteLink, g.err
}

func (g *groupServer) LeaveGroup(_ context.Context, group types.JID) error {
	g.joined = slices.DeleteFunc(g.joined, func(info *types.GroupInfo) bool { return info.JID == group })

	return g.err
}

func (g *groupServer) DeleteCommunity(ctx context.Context, community types.JID) error {
	if g.joinedAt(community) < 0 {
		return whatsmeow.ErrIQNotFound
	}

	// The groups WhatsApp closes are gone, and the others lose their community.
	for _, group := range []types.JID{community, jid(newNewsChat), jid(generalChat)} {
		g.deleted = append(g.deleted, group)

		err := g.LeaveGroup(ctx, group)
		if err != nil {
			return err
		}
	}

	for _, group := range g.joined {
		if group.LinkedParentJID == community {
			group.LinkedParentJID = types.EmptyJID
		}
	}

	return nil
}

func (g *groupServer) joinedAt(group types.JID) int {
	return slices.IndexFunc(g.joined, func(info *types.GroupInfo) bool { return info.JID == group })
}

// added is the answer to adding Alice, whom WhatsApp addresses by LID.
func (g *groupServer) added(phone types.JID) types.GroupParticipant {
	return types.GroupParticipant{JID: jid(aliceLID), LID: jid(aliceLID), PhoneNumber: phone, Error: g.refusal}
}

func inGroup(t *testing.T, server *groupServer) *whatsapp.Client {
	t.Helper()

	client, _ := pairedOffline(t, filepath.Join(t.TempDir(), "bot.db"))
	client.UseGroups(server)

	return client
}

func TestAMemberIsFoundByWhatAPersonTypes(t *testing.T) {
	t.Parallel()

	client := inGroup(t, newGroup())
	alice := messaging.Entity{Address: alicePhone, Name: "+51900000001", Mention: aliceMention}

	for ref, want := range map[string]messaging.Entity{
		aliceMention:       alice,
		"+51900000001":     alice,
		alicePhone:         alice,
		"@200000000000003": {Address: hiddenLID, Name: "200000000000003", Mention: "@200000000000003"},
	} {
		got, err := client.FindMember(t.Context(), groupChat, ref)
		if err != nil || got != want {
			t.Errorf("FindMember(%q) = %+v, %v; want %+v", ref, got, err, want)
		}
	}

	for _, ref := range []string{"@alice", "@", "+51999999999"} {
		_, err := client.FindMember(t.Context(), groupChat, ref)
		if _, ok := errors.AsType[*messaging.RefusalError](err); !ok {
			t.Errorf("FindMember(%q) = %v, want a refusal", ref, err)
		}
	}
}

func TestOnlyGroupAdminsMayUseTheBot(t *testing.T) {
	t.Parallel()

	withoutBot := newGroup()
	withoutBot.members[0].IsAdmin = false

	tests := []struct {
		name   string
		server *groupServer
		actor  messaging.Address
		action messaging.Action
		target messaging.Address
		ok     bool
	}{
		{"an admin configures the bot", withoutBot, adminPhone, messaging.ManageCommunity, "", true},
		{"a member does not", newGroup(), alicePhone, messaging.ManageCommunity, "", false},
		{"nor someone outside the group", newGroup(), "51999999999@s.whatsapp.net", messaging.ManageCommunity, "", false},
		{"nor a sender without an address", newGroup(), "", messaging.ManageCommunity, "", false},
		{"an admin warns a member", withoutBot, adminPhone, messaging.WarnMember, alicePhone, true},
		{"an admin kicks a member", newGroup(), adminPhone, messaging.KickMember, alicePhone, true},
		{"an admin kicks a member with a hidden number", newGroup(), adminPhone, messaging.KickMember, hiddenLID, true},
		{"a member kicks nobody", newGroup(), alicePhone, messaging.KickMember, hiddenLID, false},
		{"the bot must be an admin to kick", withoutBot, adminPhone, messaging.KickMember, alicePhone, false},
		{"an admin is not kicked", newGroup(), adminPhone, messaging.KickMember, ownPhone, false},
		{"the bot kicks a member on its own", newGroup(), ownPhone, messaging.KickMember, alicePhone, true},
		{"but only as an admin", withoutBot, ownPhone, messaging.KickMember, alicePhone, false},
		{"groups have no timeouts", newGroup(), adminPhone, messaging.TimeOutMember, alicePhone, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := inGroup(t, test.server).Authorize(t.Context(), groupChat, test.actor, test.action, test.target)

			_, refused := errors.AsType[*messaging.RefusalError](err)
			if refused == test.ok || (err != nil && !refused) {
				t.Errorf("Authorize() = %v, want allowed = %t", err, test.ok)
			}
		})
	}
}

func TestKickRemovesTheMember(t *testing.T) {
	t.Parallel()

	server := newGroup()
	client := inGroup(t, server)

	server.refusal = 403

	err := client.Kick(t.Context(), groupChat, alicePhone, "spam")
	if _, ok := errors.AsType[*messaging.RefusalError](err); !ok {
		t.Errorf("Kick() refused by WhatsApp = %v, want a refusal", err)
	}

	server.refusal = 0

	err = client.Kick(t.Context(), groupChat, alicePhone, "spam")
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.FindMember(t.Context(), groupChat, alicePhone)
	if err == nil || len(server.members) != 3 {
		t.Errorf("the group has %d members, want Alice alone gone", len(server.members))
	}
}

func TestAGroupTheBotLeftIsARefusal(t *testing.T) {
	t.Parallel()

	client := inGroup(t, &groupServer{err: whatsmeow.ErrNotInGroup})

	err := client.Kick(t.Context(), groupChat, alicePhone, "")
	if _, ok := errors.AsType[*messaging.RefusalError](err); !ok {
		t.Errorf("Kick() = %v, want a refusal", err)
	}
}

func TestPeopleWhoJoinAGroupAreReported(t *testing.T) {
	t.Parallel()

	client := inGroup(t, newGroup())
	got := listen(t, client)

	client.Dispatch(&events.GroupInfo{JID: jid(groupChat), Leave: []types.JID{jid(hiddenLID)}})
	client.Dispatch(&events.GroupInfo{JID: jid(groupChat), Join: []types.JID{jid(ownPhone), jid(aliceLID)}})

	want := []messaging.Event{messaging.MemberJoined{
		Community: groupChat, Lobby: groupChat,
		User: alicePhone, Name: "+51900000001", Mention: aliceMention,
	}}
	if !slices.Equal(*got, want) {
		t.Errorf("reported %+v, want %+v", *got, want)
	}
}

// WhatsApp answers with the members from before the join for a moment.
func TestSomebodyWhoJustJoinedIsMentioned(t *testing.T) {
	t.Parallel()

	server := newGroup()
	server.members = server.members[:2]
	client := inGroup(t, server)
	listen(t, client)

	client.Dispatch(&events.GroupInfo{JID: jid(groupChat), Join: []types.JID{jid(aliceLID)}})

	extended := client.TextMessage(t.Context(), jid(groupChat), "Hi "+aliceMention+"!").GetExtendedTextMessage()
	if !slices.Equal(extended.GetContextInfo().GetMentionedJID(), []string{aliceLID}) {
		t.Errorf("sent %v, want the greeting mentioning %s", extended, aliceLID)
	}
}

func TestAMentionInAGroupListsTheMember(t *testing.T) {
	t.Parallel()

	const greeting = "Hi " + aliceMention + " and @123"

	server := newGroup()
	client := inGroup(t, server)

	extended := client.TextMessage(t.Context(), jid(groupChat), greeting).GetExtendedTextMessage()
	if extended.GetText() != greeting || !slices.Equal(extended.GetContextInfo().GetMentionedJID(), []string{aliceLID}) {
		t.Errorf("sent %v, want the greeting mentioning only %s", extended, aliceLID)
	}

	// Whom a message notifies is listed once, named in it or not.
	for _, text := range []string{greeting, "Hi"} {
		notifies := client.TextMessage(t.Context(), jid(groupChat), text, jid(aliceLID)).GetExtendedTextMessage()
		if notifies.GetText() != text || !slices.Equal(notifies.GetContextInfo().GetMentionedJID(), []string{aliceLID}) {
			t.Errorf("sent %v, want %q to notify only %s", notifies, text, aliceLID)
		}
	}

	// A failed lookup must not cost the message.
	server.err = whatsmeow.ErrIQRateOverLimit

	if got := client.TextMessage(t.Context(), jid(groupChat), greeting).GetConversation(); got != greeting {
		t.Errorf("sent %q without the group's members, want the plain greeting", got)
	}
}
