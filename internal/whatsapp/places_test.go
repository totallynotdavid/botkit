package whatsapp_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/totallynotdavid/botkit/internal/whatsapp"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	communityJID      = "120363000000000002@g.us"
	announcementsChat = "120363000000000003@g.us"
)

// newCommunity is a community with groupChat and an announcement group. Alice
// and the member with a hidden number are in its groups, and only its admins
// are in its own list.
func newCommunity() *groupServer {
	server := newGroup()
	server.members = server.members[:2]
	server.linked = []types.JID{jid("200000000000009@lid"), jid(aliceLID), jid(hiddenLID)}
	server.joined = []*types.GroupInfo{
		{JID: jid(communityJID), GroupParent: types.GroupParent{IsParent: true}},
		linkedGroup(groupChat, false),
		linkedGroup(announcementsChat, true),
	}

	return server
}

func linkedGroup(group string, announcements bool) *types.GroupInfo {
	return &types.GroupInfo{
		JID:               jid(group),
		GroupLinkedParent: types.GroupLinkedParent{LinkedParentJID: jid(communityJID)},
		GroupIsDefaultSub: types.GroupIsDefaultSub{IsDefaultSubGroup: announcements},
	}
}

// listen connects client and returns the events it reports.
func listen(t *testing.T, client *whatsapp.Client) *[]messaging.Event {
	t.Helper()

	// The phone number of a member who writes or joins comes from this map.
	err := client.PutLIDMapping(t.Context(), jid(aliceLID), jid(alicePhone))
	if err != nil {
		t.Fatal(err)
	}

	var got []messaging.Event

	err = client.Connect(t.Context(), func(evt messaging.Event) { got = append(got, evt) })
	if err != nil {
		t.Fatal(err)
	}

	return &got
}

func TestAMessageCarriesTheCommunityOfItsGroup(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	client := inGroup(t, server)
	got := listen(t, client)

	communityOf := func(chat string) messaging.Address {
		client.Dispatch(incoming(jid(chat), jid(alicePhone), text("hi")))

		received, ok := (*got)[len(*got)-1].(messaging.MessageReceived)
		if !ok {
			t.Fatalf("reported %+v, want a message", (*got)[len(*got)-1])
		}

		return received.Message.Community
	}

	link := func(change events.GroupInfo) {
		change.JID = jid(groupChat)
		client.Dispatch(&change)
	}

	server.err = whatsmeow.ErrIQRateOverLimit

	if community := communityOf(alicePhone); community != "" {
		t.Errorf("a direct chat is in community %q, want none", community)
	}

	server.err = nil

	if community := communityOf(groupChat); community != communityJID {
		t.Errorf("a linked group is in %q, want its community", community)
	}

	server.joined = []*types.GroupInfo{{JID: jid(groupChat)}}

	link(events.GroupInfo{Unlink: &types.GroupLinkChange{}})

	if community := communityOf(groupChat); community != groupChat {
		t.Errorf("an unlinked group is in %q, want itself", community)
	}

	// WhatsApp not answering must not file the group somewhere else.
	server.joined = newCommunity().joined
	server.err = whatsmeow.ErrIQRateOverLimit

	link(events.GroupInfo{Link: &types.GroupLinkChange{}})

	if community := communityOf(groupChat); community != groupChat {
		t.Errorf("without an answer the group is in %q, want the last known place", community)
	}
}

func TestAGroupIsInNoKnownCommunityUntilWhatsAppAnswers(t *testing.T) {
	t.Parallel()

	client := inGroup(t, &groupServer{err: whatsmeow.ErrIQRateOverLimit})
	got := listen(t, client)

	client.Dispatch(incoming(jid(groupChat), jid(alicePhone), text("hi")))

	received, ok := (*got)[0].(messaging.MessageReceived)
	if !ok || received.Message.Community != "" {
		t.Errorf("reported %+v, want a message in no community", (*got)[0])
	}
}

func TestACommunityIsModeratedAsOne(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	client := inGroup(t, server)

	alice, err := client.FindMember(t.Context(), communityJID, "+51900000001")
	if err == nil {
		t.Errorf("FindMember() = %+v before WhatsApp disclosed the number, want a refusal", alice)
	}

	err = client.PutLIDMapping(t.Context(), jid(aliceLID), jid(alicePhone))
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.FindMember(t.Context(), communityJID, "+51900000001")
	if err != nil {
		t.Errorf("FindMember() of a member of one group = %v", err)
	}

	// Alice may be an admin of her group, which makes her none of the community.
	err = client.Authorize(t.Context(), communityJID, alicePhone, messaging.KickMember, hiddenLID)
	if _, ok := errors.AsType[*messaging.RefusalError](err); !ok {
		t.Errorf("Authorize() of a member = %v, want a refusal", err)
	}

	err = client.Authorize(t.Context(), communityJID, adminPhone, messaging.KickMember, alicePhone)
	if err != nil {
		t.Errorf("Authorize() of an admin = %v", err)
	}

	err = client.Kick(t.Context(), communityJID, alicePhone, "spam")
	if err != nil {
		t.Fatal(err)
	}

	if slices.Contains(server.linked, jid(aliceLID)) || len(server.linked) != 2 {
		t.Errorf("the community's groups have %v, want Alice alone gone", server.linked)
	}
}

func TestTheAnnouncementsOfAGroupAndOfACommunity(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		server    *groupServer
		community messaging.Address
		want      messaging.Address
	}{
		"a community":           {newCommunity(), communityJID, announcementsChat},
		"a group on its own":    {newGroup(), groupChat, groupChat},
		"an unlisted community": {&groupServer{members: newGroup().members, linked: []types.JID{}}, communityJID, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			found, err := inGroup(t, test.server).FindAnnouncements(t.Context(), test.community)
			if found.Address != test.want {
				t.Errorf("FindAnnouncements() = %+v, %v; want %q", found, err, test.want)
			}

			_, refused := errors.AsType[*messaging.RefusalError](err)
			if refused != (test.want == "") {
				t.Errorf("FindAnnouncements() = %v, want a refusal only without a chat", err)
			}
		})
	}
}

func TestTheBotMustBeAnAdminToAnnounceInACommunity(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	server.members[0].IsAdmin = false

	_, err := inGroup(t, server).FindAnnouncements(t.Context(), communityJID)

	refusal, ok := errors.AsType[*messaging.RefusalError](err)
	if !ok || !refusal.Denied {
		t.Errorf("FindAnnouncements() = %v, want it denied", err)
	}
}

func TestAMemberListedWithoutANumberIsFoundByIt(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	server.members[1].PhoneNumber = types.JID{}
	client := inGroup(t, server)

	err := client.PutLIDMapping(t.Context(), server.members[1].LID, jid(adminPhone))
	if err != nil {
		t.Fatal(err)
	}

	for _, ref := range []string{adminPhone, "+51900000002", "@200000000000002"} {
		found, err := client.FindMember(t.Context(), communityJID, ref)
		if err != nil || found.Address != adminPhone {
			t.Errorf("FindMember(%q) = %+v, %v; want %s", ref, found, err, adminPhone)
		}
	}
}

func TestWhatsAppIsNotAskedForTheSameMembersTwice(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	client := inGroup(t, server)
	listen(t, client)

	server.linkedErr = whatsmeow.ErrIQRateOverLimit

	_, err := client.FindMember(t.Context(), communityJID, alicePhone)

	refusal, ok := errors.AsType[*messaging.RefusalError](err)
	if !ok || !strings.Contains(refusal.Error(), "Try again") {
		t.Errorf("FindMember() over WhatsApp's limit = %v, want a refusal that says to try again", err)
	}

	server.linkedErr = nil
	server.linkedReads = 0

	for range 2 {
		_, err = client.FindMember(t.Context(), communityJID, alicePhone)
		if err != nil {
			t.Fatal(err)
		}

		err = client.Authorize(t.Context(), communityJID, adminPhone, messaging.KickMember, alicePhone)
		if err != nil {
			t.Fatal(err)
		}
	}

	if server.linkedReads != 1 {
		t.Errorf("asked for the members %d times, want once", server.linkedReads)
	}

	newcomer := jid("200000000000004@lid")
	server.linked = append(server.linked, newcomer)
	client.Dispatch(&events.GroupInfo{JID: jid(groupChat), Join: []types.JID{newcomer}})

	_, err = client.FindMember(t.Context(), communityJID, newcomer.String())
	if err != nil {
		t.Errorf("FindMember() of someone who just joined = %v", err)
	}

	err = client.Kick(t.Context(), communityJID, alicePhone, "")
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.FindMember(t.Context(), communityJID, alicePhone)
	if err == nil {
		t.Error("FindMember() still finds a member who was kicked")
	}
}

func TestPeopleWhoJoinACommunityAreReported(t *testing.T) {
	t.Parallel()

	client := inGroup(t, newCommunity())
	got := listen(t, client)

	alice := []types.JID{jid(aliceLID)}
	// Nobody writes in the community itself, and a greeting in its announcement
	// group would notify everyone.
	client.Dispatch(&events.GroupInfo{JID: jid(communityJID), Join: alice, JoinReason: "invite"})
	client.Dispatch(&events.GroupInfo{JID: jid(announcementsChat), Join: alice, JoinReason: "linked_group_join"})
	client.Dispatch(&events.GroupInfo{JID: jid(groupChat), Join: alice, JoinReason: "invite"})
	// Alice enters one more group of the community she is in.
	client.Dispatch(&events.GroupInfo{JID: jid(groupChat), Join: alice, JoinReason: "linked_group_join"})

	joined := messaging.MemberJoined{
		Community: communityJID, User: alicePhone, Name: "+51900000001", Mention: aliceMention,
	}
	throughGroup := joined
	throughGroup.Lobby = groupChat

	if want := []messaging.Event{joined, joined, throughGroup}; !slices.Equal(*got, want) {
		t.Errorf("reported %+v, want %+v", *got, want)
	}
}
