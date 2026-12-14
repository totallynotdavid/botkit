package community_test

import (
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
)

const (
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

func TestOnlyWhoAskedConfirmsADeletionAndInTime(t *testing.T) {
	t.Parallel()

	chat := open(t)
	chat.set(t, "!create channel Chess")

	asked := time.Now()
	chat.saysAt(t, fake.Owner, deleteChess, asked)

	wantRefusal(t, chat.says(t, fake.Ana, deleteConfirm), noPermission)
	wantRefusal(t, chat.delivers(t, bot.Message{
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
	wantRefusal(t, chat.delivers(t, bot.Message{
		Chat: "chess", Sender: fake.Owner, Group: true, Community: fake.Community, Text: deleteChess,
	}), "in another place")

	direct := func(from bot.Address, text string) answer {
		return chat.delivers(t, bot.Message{Chat: from, Sender: from, Text: text, Time: time.Now()})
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
