package community_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	parent  messaging.Address = "parent"
	another messaging.Address = "another"
)

// in returns the answer to the owner's text in chat, which now belongs to
// community.
func (r *room) in(t *testing.T, chat, community messaging.Address, text string) string {
	t.Helper()

	got := r.delivers(t, messaging.Message{
		Chat: chat, Sender: fake.Owner, PushName: "owner", Group: true, Community: community,
		Text: text, Time: time.Now(),
	})
	if got.reaction != done {
		t.Fatalf("%q in %s of %s got %+v, want %s", text, chat, community, got, done)
	}

	texts := make([]string, 0, len(got.replies))
	for _, reply := range got.replies {
		texts = append(texts, reply.Text)
	}

	return strings.Join(texts, "\n")
}

func (r *room) wantIn(t *testing.T, chat, community messaging.Address, text string, want ...string) {
	t.Helper()

	got := r.in(t, chat, community, text)
	for _, part := range want {
		if strings.Count(got, part) != 1 {
			t.Errorf("%q in %s of %s = %q, want %q once", text, chat, community, got, part)
		}
	}
}

func TestAGroupKeepsItsDataWhenItIsLinkedToACommunityAndUnlinked(t *testing.T) {
	t.Parallel()

	const group = fake.General

	chat := openGroup(t)
	chat.in(t, group, group, "!welcome set Hi {user}")
	chat.in(t, group, group, "!warn @ana spam")
	chat.in(t, group, group, "!post daily 09:00 here Standup")

	// Every group of the community now has what this one had.
	chat.in(t, group, parent, "!help")
	chat.wantIn(t, another, parent, "!welcome", "Hi {user}")
	chat.wantIn(t, another, parent, "!warnings @ana", "spam")
	chat.wantIn(t, another, parent, "!posts", "Standup")

	chat.in(t, another, parent, "!warn @ana insults")

	// On its own again, the group has the warnings from both.
	chat.wantIn(t, group, group, "!warnings @ana", "spam", "insults")
	chat.wantIn(t, group, group, "!welcome", "Hi {user}")
	chat.wantIn(t, group, group, "!posts", "Standup")

	chat.wantIn(t, another, parent, "!warnings @ana", "spam", "insults")

	// Back in the community, no warning counts twice.
	chat.wantIn(t, group, parent, "!warnings @ana", "spam", "insults")
}

func TestACommunityKeepsItsOwnSettingsWhenAGroupIsLinked(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	chat.in(t, another, parent, "!welcome set Community greeting")
	chat.in(t, fake.General, fake.General, "!welcome set Group greeting")

	chat.wantIn(t, fake.General, parent, "!welcome", "Community greeting")
}

func TestAGroupThatLeavesDoesNotWriteInTheCommunityItLeft(t *testing.T) {
	t.Parallel()

	for setting, log := range map[string]messaging.Address{
		"!modlog here":          another,
		"!modlog announcements": fake.Announcements,
	} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()

			chat := openGroup(t)
			chat.in(t, another, parent, setting)
			chat.in(t, fake.General, parent, "!warn @ana spam")

			if !chat.wroteIn(log, 0) {
				t.Fatalf("the log of a warning did not go to %s", log)
			}

			before := len(chat.Sent())
			chat.in(t, fake.General, fake.General, "!warn @ana insults")

			if chat.wroteIn(log, before) {
				t.Errorf("a group on its own logged its warning in %s", log)
			}
		})
	}
}

// wroteIn reports whether the bot wrote in chat after its first skip messages.
func (r *room) wroteIn(chat messaging.Address, skip int) bool {
	return slices.ContainsFunc(r.Sent()[skip:], func(sent fake.Sent) bool { return sent.To == chat })
}

func TestAPersonWhoJoinsThroughSeveralGroupsIsGreetedOnce(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	chat.set(t, "!welcome set Hi {user}")

	// The community itself reports the person first, without a place to write.
	for _, lobby := range []messaging.Address{"", fake.General, another} {
		chat.Emit(messaging.MemberJoined{Community: fake.Community, Lobby: lobby, User: "rosa", Name: "rosa", Mention: "@rosa"})
		chat.settle(t)
	}

	var greeted []messaging.Address

	for _, sent := range chat.Sent() {
		if sent.Text == "Hi @rosa" {
			greeted = append(greeted, sent.To)
		}
	}

	if len(greeted) != 1 || greeted[0] != fake.General {
		t.Errorf("rosa was greeted in %v, want only %s", greeted, fake.General)
	}
}
