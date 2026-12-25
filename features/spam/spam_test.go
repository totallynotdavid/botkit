package spam_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/spam"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// spammer is the member who misbehaves.
const spammer = "ana"

func bouncer() botkit.Bot {
	return botkit.Bot{
		Name: "bouncer", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{spam.New},
	}
}

func expectRemoved(t *testing.T, got botkittest.Answer, removed bool) {
	t.Helper()

	if got.Deleted != removed {
		t.Errorf("deleted = %v, want %v; the bot said %q", got.Deleted, removed, got.Text())
	}
}

func TestTheThirdRemovalInADayBansTheAuthor(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, bouncer())

	expectRemoved(t, room.Write(spammer, "buy now"), false)
	expectRemoved(t, room.Write(spammer, "Buy  now"), false)

	third := room.Write(spammer, "buy now")
	expectRemoved(t, third, true)
	expectRemoved(t, room.Write(spammer, "buy now"), true)

	last := room.Write(spammer, "buy now")
	if len(third.Banned) != 0 || len(last.Banned) != 1 || last.Banned[0] != spammer {
		t.Errorf("banned %v then %v, want ana only at the third removal", third.Banned, last.Banned)
	}

	if last.Text() != "I removed ana for spam." {
		t.Errorf("the bot said %q", last.Text())
	}
}

func TestAFloodIsRemovedUntilItStops(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, bouncer())

	for i := range 5 {
		expectRemoved(t, room.Write(spammer, "line "+strconv.Itoa(i)), false)
	}

	expectRemoved(t, room.Write(spammer, "line 5"), true)
	expectRemoved(t, room.Write("luis", "hello"), false)

	room.Advance(time.Minute)
	expectRemoved(t, room.Write(spammer, "calm again"), false)
}

func TestOnlyANewcomerMayNotShareALinkAtFirst(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, bouncer())
	room.Join("eva")

	expectRemoved(t, room.Write(spammer, "see https://example.com/a"), false)
	expectRemoved(t, room.Write("eva", "see https://example.com/b"), true)

	for _, text := range []string{"hi", "I am Eva", "nice to meet you"} {
		expectRemoved(t, room.Write("eva", text), false)
	}

	expectRemoved(t, room.Write("eva", "see https://example.com/c"), false)
}

func TestAdminsBlockWordsForMembersOnly(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, bouncer())

	if got := room.Write(spammer, "!blockword add hello"); got.Reaction != "🚫" {
		t.Errorf("a member blocked a word: %+v", got)
	}

	room.Write("owner", "!blockword add Free crypto")

	expectRemoved(t, room.Write(spammer, "get FREE, crypto!"), true)
	expectRemoved(t, room.Write(spammer, "cryptography is free"), false)
	expectRemoved(t, room.Write("owner", "no free crypto here"), false)

	if got := room.Write("owner", "!blockword list"); got.Text() != "Blocked: free crypto" {
		t.Errorf("the list is %q", got.Text())
	}

	room.Write("owner", "!blockword remove free crypto")
	expectRemoved(t, room.Write("luis", "free crypto"), false)
}

func TestAnAdminMarksSpamByReplying(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, bouncer())
	offer := botkittest.Message{ID: "900", From: spammer, Text: "Earn money from home today"}

	if got := room.Reply("luis", offer, "!spam"); got.Deleted || len(got.Banned) != 0 {
		t.Errorf("a member marked spam: %+v", got)
	}

	room.Join(spammer)
	room.Rename(spammer, "Ana Ruiz")

	got := room.Reply("owner", offer, "!spam")
	if !got.Deleted || len(got.Banned) != 1 || got.Banned[0] != spammer || got.Reaction != "✅" {
		t.Errorf("marking spam did %+v, want it deleted and ana banned", got)
	}

	// The same text from anyone else is spam now.
	expectRemoved(t, room.Write("luis", "earn money from HOME today"), true)

	rows := room.Page("spam", "Removed").Rows
	if len(rows) != 2 {
		t.Fatalf("the website lists %d removals, want 2", len(rows))
	}

	// The list is newest first, so the marked one is last.
	if name := rows[1].Cells[1]; name != "Ana Ruiz" {
		t.Errorf("the website names the marked author %v", name)
	}

	room.Press("spam", "Removed", "Not spam", rows[0].ID, "{}")
	expectRemoved(t, room.Write("luis", "Earn money from home today"), false)
}

func TestEditingAMessageIntoSpamRemovesIt(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, bouncer())
	room.Write("owner", "!blockword add casino")

	expectRemoved(t, room.Write("luis", "hello"), false)
	expectRemoved(t, room.Edit("luis", "hello again"), false)
	expectRemoved(t, room.Edit("luis", "casino"), true)

	if got := room.Edit("owner", "!blockword list"); got.Text() != "" {
		t.Errorf("an edited command ran: %q", got.Text())
	}
}
