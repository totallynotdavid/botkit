package whatsapp_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/totallynotdavid/botkit/messaging"
)

// newGroupJID is the group or community called newName that the server makes on
// request, and newNewsChat the announcement group of such a community.
const (
	newName     = "Readers"
	newGroupJID = "120363000000000004@g.us"
	newNewsChat = "120363000000000005@g.us"
	generalChat = "120363000000000006@g.us"
	inviteLink  = whatsmeow.InviteLinkPrefix + "Made"
)

func TestWhoeverAsksForAPlaceIsItsAdmin(t *testing.T) {
	t.Parallel()

	for name, create := range map[string]func(messaging.Founder, messaging.ChatMaker) (messaging.NewPlace, error){
		"a community": func(founder messaging.Founder, _ messaging.ChatMaker) (messaging.NewPlace, error) {
			return founder.CreateCommunity(t.Context(), alicePhone, newName)
		},
		"a group in a community": func(_ messaging.Founder, maker messaging.ChatMaker) (messaging.NewPlace, error) {
			return maker.CreateChat(t.Context(), communityJID, alicePhone, messaging.ChatSpec{Name: newName})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			server := newCommunity()
			client := inGroup(t, server)

			made, err := create(client, client)
			if err != nil {
				t.Fatal(err)
			}

			want := messaging.NewPlace{
				Entity: messaging.Entity{Address: newGroupJID, Name: newName, Mention: newName}, Link: inviteLink,
			}
			if made != want {
				t.Errorf("made %+v, want %+v", made, want)
			}

			if !slices.Equal(server.promoted, []string{newGroupJID + " " + aliceLID}) {
				t.Errorf("promoted %v, want Alice in the new place", server.promoted)
			}
		})
	}
}

func TestOnlyAdminsWriteInAGroupForAnnouncements(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	client := inGroup(t, server)

	for _, announcements := range []bool{true, false} {
		_, err := client.CreateChat(
			t.Context(), communityJID, alicePhone, messaging.ChatSpec{Name: "Club news", Announcements: announcements})
		if err != nil {
			t.Fatal(err)
		}

		if made := server.joined[len(server.joined)-1]; made.IsAnnounce != announcements {
			t.Errorf("Announcements: %t made a group with IsAnnounce = %t", announcements, made.IsAnnounce)
		}
	}
}

func TestSomeoneWhoCannotBeAddedIsAnAdminOnceTheyEnter(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	server.refusal = 403
	client := inGroup(t, server)
	listen(t, client)

	community, err := client.CreateCommunity(t.Context(), alicePhone, newName)
	if err != nil || !community.Pending || community.Link != inviteLink {
		t.Fatalf("CreateCommunity() = %+v, %v; want it pending with a link", community, err)
	}

	enter := func(group, who string) {
		client.Dispatch(&events.GroupInfo{JID: jid(group), Join: []types.JID{jid(who)}})
	}

	server.refusal = 0

	enter(newNewsChat, hiddenLID)
	enter(groupChat, aliceLID)

	if len(server.promoted) != 0 {
		t.Errorf("promoted %v, want nobody but Alice in her own community", server.promoted)
	}

	// Whoever enters a community shows up in its announcement group.
	enter(newNewsChat, aliceLID)
	enter(newNewsChat, aliceLID)

	if !slices.Equal(server.promoted, []string{newGroupJID + " " + aliceLID}) {
		t.Errorf("promoted %v, want Alice once in the community", server.promoted)
	}
}

func TestTheBotsOwnAccountNeedsNoPromotion(t *testing.T) {
	t.Parallel()

	server := newCommunity()

	made, err := inGroup(t, server).CreateCommunity(t.Context(), ownPhone, newName)
	if err != nil || made.Pending || len(server.promoted) != 0 {
		t.Errorf("CreateCommunity() = %+v, %v with %v promoted, want nothing to do", made, err, server.promoted)
	}
}

func TestANameWhatsAppRefusesIsAnswered(t *testing.T) {
	t.Parallel()

	_, err := inGroup(t, newCommunity()).CreateChat(
		t.Context(), communityJID, alicePhone, messaging.ChatSpec{Name: strings.Repeat("long ", 10)})

	refusal, ok := errors.AsType[*messaging.RefusalError](err)
	if !ok || !strings.Contains(refusal.Text, "shorter") {
		t.Errorf("CreateChat() = %v, want a refusal of the name", err)
	}
}

func TestANewGroupTakesACommunityAndItsAdmins(t *testing.T) {
	t.Parallel()

	withoutBot := newCommunity()
	withoutBot.members[0].IsAdmin = false

	for name, test := range map[string]struct {
		server *groupServer
		chat   messaging.Address
		actor  messaging.Address
		says   string
	}{
		"an admin":            {newCommunity(), communityJID, adminPhone, ""},
		"a member":            {newCommunity(), communityJID, alicePhone, "You need to be an admin"},
		"the bot is no admin": {withoutBot, communityJID, adminPhone, "I need to be an admin"},
		"a group on its own":  {newGroup(), groupChat, adminPhone, "in no community"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := inGroup(t, test.server).Authorize(t.Context(), test.chat, test.actor, messaging.ArrangeChats, "")

			refusal, refused := errors.AsType[*messaging.RefusalError](err)
			if refused != (test.says != "") || (refused && !strings.Contains(refusal.Text, test.says)) {
				t.Errorf("Authorize() = %v, want %q", err, test.says)
			}
		})
	}
}

func TestAChannelTheBotMadeNeedsNoSetting(t *testing.T) {
	t.Parallel()

	client := withChannel(t, types.NewsletterRoleOwner)

	made, err := client.CreateBroadcast(t.Context(), "News")
	if err != nil || made.Address != newsJID || made.Link != newsLink {
		t.Fatalf("CreateBroadcast() = %+v, %v", made, err)
	}

	found, err := client.FindBroadcast(t.Context(), made.Link)
	if err != nil || found.Address != newsJID || !found.Own {
		t.Errorf("FindBroadcast() = %+v, %v; want the new channel as the bot's own", found, err)
	}

	// The client is offline, so a post that is allowed fails later.
	_, err = client.SendText(t.Context(), newsJID, "Hello")
	if _, refused := errors.AsType[*messaging.RefusalError](err); err == nil || refused {
		t.Errorf("SendText() = %v, want it allowed", err)
	}
}
