package whatsapp_test

import (
	"errors"
	"slices"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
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
func listen(t *testing.T, client *whatsapp.Client) *[]bot.Event {
	t.Helper()

	// The phone number of a member who writes or joins comes from this map.
	err := client.PutLIDMapping(t.Context(), jid(aliceLID), jid(alicePhone))
	if err != nil {
		t.Fatal(err)
	}

	var got []bot.Event

	err = client.Connect(t.Context(), func(evt bot.Event) { got = append(got, evt) })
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

	communityOf := func(chat string) bot.Address {
		client.Dispatch(incoming(jid(chat), jid(alicePhone), text("hi")))

		received, ok := (*got)[len(*got)-1].(bot.MessageReceived)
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

	received, ok := (*got)[0].(bot.MessageReceived)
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
	err = client.Authorize(t.Context(), communityJID, alicePhone, bot.KickMember, hiddenLID)
	if _, ok := errors.AsType[*bot.RefusalError](err); !ok {
		t.Errorf("Authorize() of a member = %v, want a refusal", err)
	}

	err = client.Authorize(t.Context(), communityJID, adminPhone, bot.KickMember, alicePhone)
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

	joined := bot.MemberJoined{
		Community: communityJID, User: alicePhone, Name: "+51900000001", Mention: aliceMention,
	}
	throughGroup := joined
	throughGroup.Lobby = groupChat

	if want := []bot.Event{joined, joined, throughGroup}; !slices.Equal(*got, want) {
		t.Errorf("reported %+v, want %+v", *got, want)
	}
}
