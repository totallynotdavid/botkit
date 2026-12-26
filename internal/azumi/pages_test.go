package azumi_test

import (
	"context"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/internal/azumi"
	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/module"
)

const (
	trip       = "the trip is on Friday"
	noteField  = "note"
	forgetting = "forget"
)

// expectForm checks what the form of the only row of a page has. A field that want
// leaves out may be anything.
func expectForm(t *testing.T, room *botkittest.Room, feature, title string, want map[string]any) {
	t.Helper()

	rows := room.Page(feature, title).Rows
	if len(rows) != 1 {
		t.Fatalf("%q of %s has the rows %v, want one", title, feature, rows)
	}

	for field, value := range want {
		if got := rows[0].Values[field]; got != value {
			t.Errorf("%s of %q in %s is %v, want %v", field, title, feature, got, value)
		}
	}
}

func expectNoRows(t *testing.T, room *botkittest.Room, feature, title string) {
	t.Helper()

	if rows := room.Page(feature, title).Rows; len(rows) != 0 {
		t.Errorf("%q of %s still has %v", title, feature, rows)
	}
}

func TestTheOperatorChangesWhatAGroupHas(t *testing.T) {
	t.Parallel()

	room, _, _ := votedGroup(t, azumi.Bot())

	for _, one := range []struct {
		feature, title string
		add, change    string
		want           map[string]any
	}{
		{
			leaderboard, groups, watched + `}`,
			`{"on": false, "when": "0 * * * *", "quietFrom": 22, "quietTo": 7, "most": 3, "language": "Spanish", "note": "calm"}`,
			map[string]any{
				"on": false, "when": "0 * * * *", "quietFrom": 22, "quietTo": 7, "most": 3, "news": false, "picture": false,
				"language": "Spanish", noteField: "calm",
			},
		},
		{
			removals, groups, onItsOwn,
			`{"on": false, "onRequest": true, "warnHours": 5, "most": 4, "note": "We swim."}`,
			map[string]any{
				"on": false, "onRequest": true, "onOwn": false, "warnFirst": false, "warnHours": 5, "most": 4, noteField: "We swim.",
			},
		},
		{
			"summaries", summaries, morning,
			`{"source": "announcements", "target": "general", "when": "0 10 * * *", "on": false}`,
			map[string]any{"source": fake.Announcements, "target": fake.General, "when": "0 10 * * *", "on": false},
		},
		{
			supportersPage, supportersList, `{"name": "Luis", "who": "luis, 51999", "via": "Yape", "weight": 2}`,
			`{"name": "Lucho", "who": "51999, ana", "weight": 3, "note": "twice"}`,
			map[string]any{"name": "Lucho", "who": "51999, ana", "weight": 3, noteField: "twice"},
		},
	} {
		expectSaid(t, room.Press(one.feature, one.title, "Add", "", one.add), "Added.")

		change := "Change"
		if one.feature == supportersPage {
			change = "Edit"
		}

		row := room.Page(one.feature, one.title).Rows[0].ID
		expectSaid(t, room.Press(one.feature, one.title, change, row, one.change), "Saved.")
		expectForm(t, room, one.feature, one.title, one.want)

		remove := "Delete"
		if one.feature == supportersPage {
			remove = "Remove"
		}

		room.Press(one.feature, one.title, remove, row, nothing)
		expectNoRows(t, room, one.feature, one.title)
	}
}

// forgetful is the bot with a command that says that its chat no longer exists.
func forgetful() botkit.Bot {
	bot := azumi.Bot()
	bot.Commands = []string{forgetting}
	bot.Modules = append(bot.Modules, func(context.Context, module.Host) (module.Module, error) {
		return module.Module{Name: "forgetful", Commands: []module.Command{{
			Name: forgetting, Description: "Forget this chat", Usage: forgetting,
			Run: func(ctx context.Context, req module.Request) error { return req.Forget(ctx, req.Message.Chat) },
		}}}, nil
	})

	return bot
}

func TestAGroupThatIsGoneLeavesNothing(t *testing.T) {
	t.Parallel()

	room, model, _ := votedGroup(t, forgetful())
	other := room.In(elsewhere)

	for _, in := range []*botkittest.Room{room, other} {
		tell(in, model, ana, "remember", `{"text":"`+trip+`"}`)
		tell(in, model, ana, "add_tasks", `{"items":["Pack"]}`)
		remind(in, model, `"minutes": 3000`)
	}

	room.Press(joining, groups, "Add", "", freely)
	room.Press(leaderboard, groups, "Add", "", watched+`}`)
	room.Press(removals, groups, "Add", "", onRequest)
	room.Press("summaries", summaries, "Add", "", morning)
	room.Press(githubPage, "Chosen chats", "Add", "", `{"chat": "general"}`)
	triesToRemove(model)
	room.Reply(owner, writtenBy(luis), tag+" remove them")
	room.Write(ana, trip)

	room.Write(owner, "!"+forgetting)

	for _, title := range []string{memories, checklist, reminding} {
		if left := room.Loads(title, fake.General); len(left) != 0 {
			t.Errorf("the group still has %s %v", title, left)
		}

		if kept := room.Loads(title, elsewhere); len(kept) != 1 {
			t.Errorf("the other group has %s %v, want its own", title, kept)
		}
	}

	expectNoRows(t, room, joining, groups)
	expectNoRows(t, room, leaderboard, groups)
	expectNoRows(t, room, removals, groups)
	expectNoRows(t, room, removals, "What it did")
	expectNoRows(t, room, "summaries", summaries)
	expectNoRows(t, room, githubPage, "Chosen chats")

	// The bot also has neither the conversation nor the messages.
	model.Next(aitest.Says(done))
	room.Write(ana, tag+" hello")

	if turns := model.Heard().Turns; len(turns) != 1 {
		t.Errorf("the model read %v, want only the new message", turns)
	}

	room.Press("summaries", summaries, "Add", "", morning)
	model.Next(aitest.Says("Ana said hello."))
	room.SkipAhead(23 * time.Hour)
	expectPart(t, model.Heard().Last(), "hello")
	expectNoPart(t, model.Heard().Last(), trip)
}
