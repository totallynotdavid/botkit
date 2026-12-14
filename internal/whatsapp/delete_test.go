package whatsapp_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/messaging"
)

// withMadeGroup has the group that the bot made in the community.
func withMadeGroup() *groupServer {
	server := newGroup()
	server.joined = []*types.GroupInfo{{
		JID: jid(newGroupJID), GroupName: types.GroupName{Name: newName},
		GroupLinkedParent: types.GroupLinkedParent{LinkedParentJID: jid(communityJID)},
	}}

	return server
}

func TestADeletedGroupIsEmptyAndLeft(t *testing.T) {
	t.Parallel()

	server := withMadeGroup()
	group := server.joined[0]

	err := inGroup(t, server).DeleteChat(t.Context(), communityJID, newGroupJID)
	if err != nil {
		t.Fatal(err)
	}

	if len(server.members) != 1 || server.members[0].PhoneNumber != jid(ownPhone) {
		t.Errorf("%+v were in the group when the bot left, want only the bot", server.members)
	}

	if !group.LinkedParentJID.IsEmpty() {
		t.Error("the group is still in the community")
	}

	if len(server.joined) != 0 {
		t.Error("the bot is still in the group")
	}
}

func TestAGroupThatCannotBeEmptiedStays(t *testing.T) {
	t.Parallel()

	server := withMadeGroup()
	server.refusal = http.StatusForbidden

	err := inGroup(t, server).DeleteChat(t.Context(), communityJID, newGroupJID)

	if _, refused := errors.AsType[*messaging.RefusalError](err); !refused {
		t.Errorf("DeleteChat() = %v, want a refusal", err)
	}

	if len(server.joined) != 1 || server.joined[0].LinkedParentJID != jid(communityJID) {
		t.Errorf("the bot left %+v, want the group in its community", server.joined)
	}
}

func TestDeletingWhatIsGoneSucceeds(t *testing.T) {
	t.Parallel()

	server := newCommunity()
	client := inGroup(t, server)

	_, err := client.CreateCommunity(t.Context(), alicePhone, newName)
	if err != nil {
		t.Fatal(err)
	}

	// A group made in the community stays when the community ends.
	const made = "120363000000000007@g.us"

	server.joined = append(server.joined, &types.GroupInfo{
		JID: jid(made), GroupLinkedParent: types.GroupLinkedParent{LinkedParentJID: jid(newGroupJID)},
	})

	// The second try finds nothing left to close.
	for try, want := range [][]messaging.Address{{newNewsChat, generalChat}, nil} {
		closed, err := client.DeleteCommunity(t.Context(), newGroupJID)
		if err != nil || !slices.Equal(closed, want) || server.joinedAt(jid(newGroupJID)) >= 0 {
			t.Errorf("DeleteCommunity() number %d = %v, %v; want %v and the community gone", try+1, closed, err, want)
		}
	}

	server.err = whatsmeow.ErrNotInGroup

	err = client.DeleteChat(t.Context(), communityJID, newGroupJID)
	if err != nil {
		t.Errorf("DeleteChat() of a group the bot left = %v", err)
	}

	err = withChannel(t, types.NewsletterRoleOwner).DeleteBroadcast(t.Context(), "120363000000000098@newsletter")
	if err != nil {
		t.Errorf("DeleteBroadcast() of a channel that is gone = %v", err)
	}
}

func TestADeletedChannelTakesNoMorePosts(t *testing.T) {
	t.Parallel()

	client := withChannel(t, types.NewsletterRoleOwner)

	_, err := client.CreateBroadcast(t.Context(), "News")
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.FindBroadcast(t.Context(), newsLink)
	if err != nil {
		t.Fatalf("the new channel takes no posts: %v", err)
	}

	err = client.DeleteBroadcast(t.Context(), newsJID)
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.FindBroadcast(t.Context(), newsLink)
	if _, refused := errors.AsType[*messaging.RefusalError](err); !refused {
		t.Errorf("FindBroadcast() = %v, want a refusal", err)
	}
}
