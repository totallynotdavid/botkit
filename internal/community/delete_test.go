package community_test

import (
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/messaging"
)

const (
	// chess is the address of the channel that "!create channel Chess" makes.
	chess         = messaging.Address("chess")
	deleteChess   = "!delete chess"
	deleteConfirm = "!delete confirm"
	nothing       = "nothing to confirm"
)

// wantRefusal checks that got refuses with a text that has reason in it.
func wantRefusal(t *testing.T, got answer, reason string) {
	t.Helper()

	if got.reaction == done || len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, reason) {
		t.Errorf("got %+v, want a refusal with %q", got, reason)
	}
}

func TestAMadePlaceIsDeletedOnceConfirmed(t *testing.T) {
	t.Parallel()

	for name, start := range services() {
		for _, kind := range placeKinds() {
			if name == aServer && kind == "community" {
				continue // Discord has no way to make one.
			}

			t.Run(name+" "+kind, func(t *testing.T) {
				t.Parallel()
				makeAndDelete(t, start(t), kind)
			})
		}
	}
}

func makeAndDelete(t *testing.T, chat *room, kind string) {
	t.Helper()

	chat.set(t, "!create "+kind+" Chess")

	got := chat.says(t, fake.Owner, deleteChess)
	if got.reaction != done || !strings.Contains(got.replies[0].Text, "cannot be undone") {
		t.Errorf("delete got %+v, want a warning", got)
	}

	if len(chat.Made()) != 1 {
		t.Fatal("the place was deleted before the confirmation")
	}

	chat.set(t, deleteConfirm)

	if made := chat.Made(); len(made) != 0 {
		t.Errorf("%v is still there", made)
	}

	wantRefusal(t, chat.says(t, fake.Owner, deleteConfirm), nothing)
	wantRefusal(t, chat.says(t, fake.Owner, deleteChess), "I made none")
}

// What the bot keeps about a place goes with the place, or later commands write
// to somewhere that no longer exists.
func TestADeletedPlaceIsForgotten(t *testing.T) {
	t.Parallel()

	t.Run("the posts to a channel and the channel as a feed", func(t *testing.T) {
		t.Parallel()

		chat := openGroup(t)
		chat.set(t, "!create channel Chess")

		var link string
		for made := range chat.Made() {
			link = made
		}

		chat.set(t, "!connect "+link)
		chat.set(t, "!post daily 09:00 "+link+" Good morning")
		chat.set(t, deleteChess)
		chat.set(t, deleteConfirm)

		wantText(t, "connections", chat.says(t, fake.Owner, connections), "connected to nothing")
		wantText(t, "posts", chat.says(t, fake.Owner, "!posts"), "no scheduled posts")
	})

	t.Run("a setting that names a channel", func(t *testing.T) {
		t.Parallel()

		chat := open(t)
		chat.set(t, "!create channel Chess")
		chat.set(t, "!welcome set Hi {user}")
		chat.set(t, "!welcome channel #chess")
		chat.set(t, deleteChess)
		chat.set(t, deleteConfirm)
		chat.Join("rosa")
		chat.settle(t)

		sent := chat.Sent()
		if last := sent[len(sent)-1]; last.To == chess || !strings.HasPrefix(last.Text, "Hi ") {
			t.Errorf("the last message was %+v, want the greeting outside the deleted channel", last)
		}
	})

	// The answer still counts, but its reminder has nowhere to go.
	t.Run("where someone answered an event", func(t *testing.T) {
		t.Parallel()

		chat := openTowns(t)
		chat.plans(t, fake.Community)
		chat.set(t, "!create channel Chess")

		got := chat.tell(t, chat.Client, messaging.Message{
			Sender: fake.Ana, Chat: chess, Community: fake.Community, Group: true, Text: "!yes", Time: planned(),
		})
		if got.reaction != done {
			t.Fatalf("!yes got %+v, want %s", got, done)
		}

		chat.set(t, deleteChess)
		chat.set(t, deleteConfirm)

		chat.wantReminders(t, gameNight().Add(-time.Hour), nil)
	})

	t.Run("the connections of a community", func(t *testing.T) {
		t.Parallel()

		const readers messaging.Address = "readers"

		chat := openGroup(t)
		chat.set(t, "!create community Readers")

		inReaders := func(text string) answer {
			return chat.delivers(t, messaging.Message{
				Chat: readers, Sender: fake.Owner, Group: true, Community: readers, Text: text, Time: time.Now(),
			})
		}

		code := codeFrom(t, inReaders(getCode))
		chat.set(t, "!connect "+code)
		inReaders(confirmTwin)
		wantText(t, "connections", chat.says(t, fake.Owner, connections), "1. ")

		chat.set(t, "!delete Readers")
		chat.set(t, deleteConfirm)

		wantText(t, "connections", chat.says(t, fake.Owner, connections), "connected to nothing")
	})

	// A community takes its announcements with it.
	t.Run("the posts to the announcements of a community", func(t *testing.T) {
		t.Parallel()

		const readers messaging.Address = "readers"

		chat := openGroup(t)
		chat.set(t, "!create community Readers")

		inReaders := func(text string) answer {
			return chat.delivers(t, messaging.Message{
				Chat: readers, Sender: fake.Owner, Group: true, Community: readers, Text: text, Time: time.Now(),
			})
		}

		inReaders("!post daily 09:00 #announcements Good morning")
		wantText(t, "posts", inReaders("!posts"), "Good morning")

		chat.set(t, "!delete Readers")
		chat.set(t, deleteConfirm)

		wantText(t, "posts", inReaders("!posts"), "no scheduled posts")
	})
}

func TestOnlyWhoAskedConfirmsADeletionAndInTime(t *testing.T) {
	t.Parallel()

	chat := open(t)
	chat.set(t, "!create channel Chess")

	asked := time.Now()
	chat.saysAt(t, fake.Owner, deleteChess, asked)

	wantRefusal(t, chat.says(t, fake.Ana, deleteConfirm), noPermission)
	wantRefusal(t, chat.delivers(t, messaging.Message{
		Chat: "book-club", Sender: fake.Owner, Group: true, Community: fake.Community, Text: deleteConfirm, Time: asked,
	}), nothing)
	wantRefusal(t, chat.saysAt(t, fake.Owner, deleteConfirm, asked.Add(6*time.Minute)), nothing)

	if len(chat.Made()) != 1 {
		t.Error("the channel was deleted")
	}
}

func TestWhatIsNotDeleted(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	chat.set(t, "!create group Chess")
	chat.set(t, "!create community Readers")

	wantRefusal(t, chat.says(t, fake.Owner, "!delete general"), "only delete places I made")
	wantRefusal(t, chat.says(t, fake.Owner, "!delete"), "!help delete")
	wantRefusal(t, chat.says(t, fake.Ana, deleteChess), noPermission)
	wantRefusal(t, chat.delivers(t, messaging.Message{
		Chat: chess, Sender: fake.Owner, Group: true, Community: fake.Community, Text: deleteChess,
	}), "in another place")

	direct := func(from messaging.Address, text string) answer {
		return chat.delivers(t, messaging.Message{Chat: from, Sender: from, Text: text, Time: time.Now()})
	}

	wantRefusal(t, direct(fake.Ana, "!delete Readers"), "I made none")
	wantRefusal(t, direct(fake.Owner, deleteChess), "I made none")

	if len(chat.Made()) != 2 {
		t.Errorf("only %v is left", chat.Made())
	}

	direct(fake.Owner, "!delete Readers")

	if got := direct(fake.Owner, deleteConfirm); got.reaction != done || len(chat.Made()) != 1 {
		t.Errorf("the owner's deletion in a direct chat got %+v", got)
	}
}
