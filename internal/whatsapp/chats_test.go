package whatsapp_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/internal/whatsapp"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	looseGroup = "120363000000000004@g.us"
	// bookClub is the name of groupChat.
	bookClub = "Book club"
)

// newNeighbors is a community, and a group of the same people in none.
func newNeighbors() *groupServer {
	server := newCommunity()
	server.joined[1].Name = bookClub
	server.joined = append(server.joined, &types.GroupInfo{
		JID: jid(looseGroup), GroupName: types.GroupName{Name: "Chess  fans"}, Participants: server.members,
	})

	return server
}

func places(t *testing.T, client *whatsapp.Client) []messaging.Address {
	t.Helper()

	chats, err := client.ListChannels(t.Context(), communityJID)
	if err != nil {
		t.Fatal(err)
	}

	found := make([]messaging.Address, 0, len(chats))
	for _, chat := range chats {
		found = append(found, chat.Address)
	}

	return found
}

func TestAGroupIsFoundByItsName(t *testing.T) {
	t.Parallel()

	client := inGroup(t, newNeighbors())

	for _, ref := range []string{bookClub, "book-club", groupChat} {
		found, err := client.FindChannel(t.Context(), communityJID, ref)
		if err != nil || found.Address != groupChat || found.Mention != bookClub {
			t.Errorf("FindChannel(%q) = %+v, %v", ref, found, err)
		}
	}

	for _, ref := range []string{"", "Chess fans", looseGroup, communityJID} {
		_, err := client.FindChannel(t.Context(), communityJID, ref)
		refusal(t, err, "can't find")
	}
}

func TestTwoGroupsWithOneNameAreNotGuessed(t *testing.T) {
	t.Parallel()

	server := newNeighbors()
	server.joined[2].Name = "book club"

	_, err := inGroup(t, server).FindChannel(t.Context(), communityJID, bookClub)
	refusal(t, err, "more than one")
}

func TestPlacesKeepOneOrder(t *testing.T) {
	t.Parallel()

	server := newNeighbors()
	server.joined[3].LinkedParentJID = jid(communityJID)
	client := inGroup(t, server)

	want := []messaging.Address{announcementsChat, groupChat, looseGroup}

	for range server.joined {
		if got := places(t, client); !slices.Equal(got, want) {
			t.Errorf("ListChannels() = %v, want %v", got, want)
		}

		server.joined = append(server.joined[1:], server.joined[0])
	}
}

func TestAGroupMovesIntoACommunityAndOut(t *testing.T) {
	t.Parallel()

	server := newNeighbors()
	client := inGroup(t, server)

	linked, err := client.LinkChat(t.Context(), communityJID, adminPhone, "chess-fans")
	if err != nil || linked.Address != looseGroup {
		t.Fatalf("LinkChat() = %+v, %v", linked, err)
	}

	if got := places(t, client); len(got) != 3 || got[2] != looseGroup {
		t.Errorf("the community has %v, want the group too", got)
	}

	err = client.UnlinkChat(t.Context(), communityJID, looseGroup)
	if err != nil {
		t.Fatal(err)
	}

	if got := places(t, client); len(got) != 2 {
		t.Errorf("the community has %v, want the group gone", got)
	}
}

func TestAGroupMovesOnlyForItsAdmins(t *testing.T) {
	t.Parallel()

	server := newNeighbors()

	// Naming a group must not tell a stranger that it exists.
	_, err := inGroup(t, server).LinkChat(t.Context(), communityJID, alicePhone, "Chess fans")
	refusal(t, err, "can't find")

	server.joined[3].Participants = server.members[1:]

	_, err = inGroup(t, server).LinkChat(t.Context(), communityJID, adminPhone, "Chess fans")
	refusal(t, err, "I need to be an admin")
}

func TestAMoveWhatsAppIgnoresIsNotReportedAsDone(t *testing.T) {
	t.Parallel()

	server := newNeighbors()
	server.stuck = true
	client := inGroup(t, server)

	_, err := client.LinkChat(t.Context(), communityJID, adminPhone, "Chess fans")
	refusal(t, err, "didn't let me")
	refusal(t, client.UnlinkChat(t.Context(), communityJID, groupChat), "didn't let me")
}

func TestACommunityKeepsItsAnnouncementGroup(t *testing.T) {
	t.Parallel()

	client := inGroup(t, newNeighbors())
	refusal(t, client.UnlinkChat(t.Context(), communityJID, announcementsChat), "always keeps")

	if got := places(t, client); len(got) != 2 {
		t.Errorf("the community has %v, want both groups", got)
	}
}

func TestOnlyACommunityTakesGroups(t *testing.T) {
	t.Parallel()

	ask := func(server *groupServer, community, actor messaging.Address) error {
		return inGroup(t, server).Authorize(t.Context(), community, actor, messaging.ArrangeChats, "")
	}

	refusal(t, ask(newGroup(), groupChat, adminPhone), "in no community")
	refusal(t, ask(newCommunity(), communityJID, alicePhone), "You need to be an admin")

	err := ask(newCommunity(), communityJID, adminPhone)
	if err != nil {
		t.Errorf("Authorize() of an admin = %v", err)
	}
}

func TestAnInviteIsTheLinkOfTheGroup(t *testing.T) {
	t.Parallel()

	server := newNeighbors()
	client := inGroup(t, server)

	invite, err := client.Invite(t.Context(), communityJID, groupChat)
	if err != nil || invite.Link != inviteLink || invite.Lasts != 0 {
		t.Errorf("Invite() = %+v, %v", invite, err)
	}

	server.err = whatsmeow.ErrGroupInviteLinkUnauthorized

	_, err = client.Invite(t.Context(), communityJID, groupChat)
	refusal(t, err, "only to admins")
}

// refusal checks that err says no with text.
func refusal(t *testing.T, err error, text string) {
	t.Helper()

	said, ok := errors.AsType[*messaging.RefusalError](err)
	if !ok || !strings.Contains(said.Text, text) {
		t.Errorf("error = %v, want a refusal with %q", err, text)
	}
}
