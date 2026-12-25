package azumi_test

import (
	"slices"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/messaging"
)

const (
	removals = "removals"
	// owner is an admin of the group.
	owner = "owner"

	// onRequest lets an admin have one person a day removed.
	onRequest = `{"chat": "general", "on": true, "onRequest": true, "warnHours": 24, "most": 1}`
	// onItsOwn lets only the bot decide, after a warning that lasts a day.
	onItsOwn = `{"chat": "general", "on": true, "onOwn": true, "warnFirst": true, "warnHours": 24, "most": 2, "note": "We climb."}`

	removeTool = "remove_from_group"
)

// strictGroup is a group where the bot removes people by rules.
func strictGroup(t *testing.T, rules string) (*botkittest.Room, *aitest.Model) {
	t.Helper()

	room, model := newGroup(t, unlimited())
	expectSaid(t, room.Press(removals, groups, "Add", "", rules), "Added.")

	return room, model
}

func TestAzumiAsksForThePermissionToRemovePeople(t *testing.T) {
	t.Parallel()

	room, _ := newGroup(t)

	if duties := room.Duties(); !slices.Contains(duties.Does, messaging.KickMember) {
		t.Errorf("the bot asks permissions for %+v, want KickMember among them", duties)
	}
}

// triesToRemove has the model ask for a removal, and then say that it is done.
func triesToRemove(model *aitest.Model) {
	model.Next(aitest.Calls(removeTool, map[string]any{"reason": "Posts spam."}), aitest.Says(done))
}

func expectKicked(t *testing.T, answer botkittest.Answer, want ...string) {
	t.Helper()

	if !slices.Equal(answer.Kicked, want) {
		t.Errorf("the bot removed %v, want %v", answer.Kicked, want)
	}
}

func writtenBy(member string) botkittest.Message {
	return botkittest.Message{ID: "quoted", From: member, Text: "Buy my coins"}
}

func TestAnAdminHasSomeoneRemoved(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// asker replies to a message of author.
		asker, author string
		rules         string
		kicked        []string
		told          string
	}{
		{name: "by a reply to their message", asker: owner, author: luis, rules: onRequest, kicked: []string{luis}, told: "out of the group"},
		{name: "but a member cannot", asker: ana, author: luis, rules: onRequest, told: "To ana:"},
		{name: "nor is an admin removed", asker: ana, author: owner, rules: onRequest, told: "To ana:"},
		{name: "nor anyone where admins may not ask", asker: owner, author: luis, rules: onItsOwn, told: "on request"},
		{name: "nor the author when they reply to the bot", asker: luis, author: "", rules: onRequest, told: "on your own"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			room, model := strictGroup(t, test.rules)
			triesToRemove(model)

			answer := room.Reply(test.asker, writtenBy(test.author), tag+" remove them")
			expectKicked(t, answer, test.kicked...)
			expectPart(t, model.Heard().Last(), test.told)
		})
	}
}

func TestTheBotWarnsBeforeItRemovesOnItsOwn(t *testing.T) {
	t.Parallel()

	room, model := strictGroup(t, onItsOwn)
	expectPart(t, situation(room, model), "We climb.")

	insults := func() botkittest.Answer {
		triesToRemove(model)

		return room.Write(luis, tag+" you are trash")
	}

	expectKicked(t, insults())
	expectPart(t, model.Heard().Last(), "first time")

	room.SkipAhead(25 * time.Hour)
	expectKicked(t, insults())
	expectPart(t, model.Heard().Last(), "first time")

	room.SkipAhead(time.Hour)
	expectKicked(t, insults(), luis)
}

func TestRemovalsHaveADailyLimit(t *testing.T) {
	t.Parallel()

	room, model := strictGroup(t, onRequest)

	asks := func(author string) botkittest.Answer {
		triesToRemove(model)

		return room.Reply(owner, writtenBy(author), tag+" remove them")
	}

	expectKicked(t, asks(luis), luis)
	expectKicked(t, asks(ana))
	expectPart(t, model.Heard().Last(), "limit")

	// Taking the group out of the list and back in does not start the day again.
	expectSaid(t, room.Press(removals, groups, "Delete", "general", `{}`), "Deleted.")
	expectSaid(t, room.Press(removals, groups, "Add", "", onRequest), "Added.")
	expectKicked(t, asks(ana))

	entries := room.Page(removals, "What it did").Rows
	outcomes := make([]any, 0, len(entries))

	for _, entry := range entries {
		outcomes = append(outcomes, entry.Cells[3])
	}

	if !slices.Equal(outcomes, []any{"refused", "refused", "removed"}) {
		t.Errorf("the page shows %v", outcomes)
	}

	room.SkipAhead(25 * time.Hour)
	expectKicked(t, asks(ana), ana)
}

func TestTheBotRemovesNobodyInOtherGroups(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	model.Next(aitest.Says(done))
	room.Write(owner, tag+" remove luis")

	if heard := model.Heard(); slices.Contains(heard.Tools, removeTool) {
		t.Errorf("the bot had the tools %v", heard.Tools)
	}
}
