package community_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const aServer = "a server"

func placeKinds() []string { return []string{"group", "channel", "announcements", "community"} }

// services opens a room on a service of each kind.
func services() map[string]func(*testing.T) *room {
	return map[string]func(*testing.T) *room{aServer: open, "a group service": openGroup}
}

func TestOnlyAPlaceForAnnouncementsIsReadOnly(t *testing.T) {
	t.Parallel()

	for name, start := range services() {
		chat := start(t)

		for _, kind := range placeKinds() {
			chat.says(t, fake.Owner, "!create "+kind+" My "+kind)
		}

		if got := chat.ReadOnly(); !slices.Equal(got, []messaging.Address{"my-announcements"}) {
			t.Errorf("%s has %v as read-only, want the place for announcements", name, got)
		}
	}
}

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
		return chat.delivers(t, messaging.Message{Chat: fake.Owner, Sender: fake.Owner, Text: text})
	}

	if got := direct("!create community Chess"); got.reaction != done {
		t.Errorf("a community got %+v, want %s", got, done)
	}

	got := direct("!create group Openings")
	if got.reaction == done || !strings.Contains(got.replies[0].Text, "in the community") {
		t.Errorf("a group got %+v, want a refusal that says where", got)
	}
}

func TestAGroupJoinsTheCommunityAndLeavesIt(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	listed := func() bool {
		got := chat.says(t, fake.Owner, "!places")
		if got.reaction != done || !strings.Contains(got.replies[0].Text, "• general") {
			t.Fatalf("places got %+v, want a list", got)
		}

		return strings.Contains(got.replies[0].Text, "• outside")
	}

	if listed() {
		t.Error("the list has a group that is not in the community")
	}

	chat.set(t, "!places add outside")

	if !listed() {
		t.Error("the list lacks the group that was added")
	}

	// A setting can name the group from then on.
	chat.set(t, "!modlog outside")
	chat.set(t, "!places remove outside")

	if listed() {
		t.Error("the list still has the group that was removed")
	}
}

func TestPlacesSaysWhyItChangedNothing(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		chat   *room
		from   messaging.Address
		text   string
		reason string
	}{
		"a channel stays in its server": {open(t), fake.Owner, "!places remove general", "can't move"},
		"an unknown group":              {openGroup(t), fake.Owner, "!places add nowhere", "can't find"},
		"no name":                       {openGroup(t), fake.Owner, "!places add", "help places"},
		"a member adds":                 {openGroup(t), fake.Ana, "!places add outside", noPermission},
		"a member looks":                {openGroup(t), fake.Ana, "!places", noPermission},
		"a member invites":              {openGroup(t), fake.Ana, "!invite", noPermission},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := test.chat.says(t, test.from, test.text)
			if got.reaction == done || !strings.Contains(got.replies[0].Text, test.reason) {
				t.Errorf("%q got %+v, want %q", test.text, got, test.reason)
			}
		})
	}
}

func TestAnInviteSaysWhereItLeadsAndHowLongItWorks(t *testing.T) {
	t.Parallel()

	server, group := open(t), openGroup(t)

	for _, test := range []struct {
		chat *room
		text string
		want string
	}{
		{server, "!invite", "Link to this community: https://example.com/join/community\nIt works for 7 days."},
		{server, "!invite #mod-log", "Link to #mod-log: https://example.com/join/mod-log\nIt works for 7 days."},
		{group, "!invite here", "Link to this chat: https://example.com/join/general\nIt works until an admin resets it."},
	} {
		got := test.chat.says(t, fake.Owner, test.text)
		if got.reaction != done || got.replies[0].Text != test.want {
			t.Errorf("%q got %+v, want %q", test.text, got, test.want)
		}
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
