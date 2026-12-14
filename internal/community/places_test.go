package community_test

import (
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
)

func placeKinds() []string { return []string{"group", "channel", "community"} }

func TestAMadeChannelTakesAnnouncements(t *testing.T) {
	t.Parallel()

	chat := open(t)

	got := chat.says(t, fake.Owner, "!create channel  Book   club")
	if got.reaction != done || got.replies[0].Text != "I made the channel #book-club." {
		t.Fatalf("create got %+v", got)
	}

	chat.set(t, "!welcome set Hi {user}")
	chat.set(t, "!welcome channel #book-club")
	chat.Join("rosa")
	chat.settle(t)

	sent := chat.Sent()
	if last := sent[len(sent)-1]; last.To != "book-club" {
		t.Errorf("the greeting went to %s, want the new channel", last.To)
	}
}

func TestAGroupServiceGivesALinkToEveryPlaceItMakes(t *testing.T) {
	t.Parallel()

	for _, kind := range placeKinds() {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			chat := openGroup(t)

			got := chat.says(t, fake.Owner, "!create "+kind+" Chess")
			if got.reaction != done || !strings.Contains(got.replies[0].Text, "https://example.com/join/chess") {
				t.Errorf("create got %+v, want the link", got)
			}
		})
	}
}

func TestWhoCannotBeAddedIsToldToEnterFirst(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	chat.KeepPrivate()

	got := chat.says(t, fake.Owner, "!create group Chess")
	if got.reaction != done || !strings.Contains(got.replies[0].Text, "could not make you an admin yet") {
		t.Errorf("create got %+v, want the missing admin named", got)
	}
}

func TestOnlyAllowedPeopleMakePlaces(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)

	for _, kind := range placeKinds() {
		got := chat.says(t, fake.Ana, "!create "+kind+" Mine")
		if got.reaction != refused {
			t.Errorf("a member's %s got %+v, want %s", kind, got, refused)
		}
	}

	if made := chat.Made(); len(made) != 0 {
		t.Errorf("a member made %v", made)
	}
}

func TestADirectChatMakesACommunityButNoGroup(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	direct := func(text string) answer {
		return chat.delivers(t, bot.Message{Chat: fake.Owner, Sender: fake.Owner, Text: text})
	}

	if got := direct("!create community Chess"); got.reaction != done {
		t.Errorf("a community got %+v, want %s", got, done)
	}

	got := direct("!create group Openings")
	if got.reaction == done || !strings.Contains(got.replies[0].Text, "in the community") {
		t.Errorf("a group got %+v, want a refusal that says where", got)
	}
}

func TestAServerCannotBeMade(t *testing.T) {
	t.Parallel()

	got := open(t).says(t, fake.Owner, "!create community Chess")
	if got.reaction == done || !strings.Contains(got.replies[0].Text, "Make it yourself") {
		t.Errorf("create community got %+v, want a refusal", got)
	}
}

func TestAPlaceNeedsAKindAndAShortName(t *testing.T) {
	t.Parallel()

	chat := open(t)

	for _, args := range []string{"", "channel", "castle Chess", "channel " + strings.Repeat("a", 101)} {
		got := chat.says(t, fake.Owner, "!create "+args)
		if got.reaction == done || len(chat.Made()) != 0 {
			t.Errorf("create %q got %+v, want a refusal", args, got)
		}
	}
}
