package yunta_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/messaging"
)

const (
	joining = "joining in"
	groups  = "Groups"
	// freely lets the bot join in after 2 messages, every 15 minutes, twice a day.
	freely = `{"chat": "general", "on": true, "every": 15, "fewest": 2, "quietFrom": 23, "quietTo": 8, "most": 2, "note": "We climb."}`

	ready = "Ready to join in"
)

// joinedGroup is a group at 10:00 where the bot joins in.
func joinedGroup(t *testing.T) (*botkittest.Room, *aitest.Model) {
	t.Helper()

	start := time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC)
	room, model := newGroup(t, botkittest.StartingAt(start), unlimited())
	expectSaid(t, room.Press(joining, groups, "Add", "", freely), "Added.")

	return room, model
}

func expectSaid(t *testing.T, got, want string) {
	t.Helper()

	if got != want {
		t.Errorf("the page said %q, want %q", got, want)
	}
}

// chatter is two messages that people write to each other.
func chatter(room *botkittest.Room, about string) {
	room.Write(ana, "who likes "+about+"?")
	room.Write(luis, about+" is great")
}

// stands checks why the bot stays silent in the group, as the page says it.
func stands(t *testing.T, room *botkittest.Room, want string) {
	t.Helper()

	if got := room.Page(joining, groups).Rows[0].Cells[1]; got != want {
		t.Errorf("the page says %q of the group, want %q", got, want)
	}
}

func TestTheBotJoinsAConversation(t *testing.T) {
	t.Parallel()

	room, model := joinedGroup(t)

	model.Next(aitest.Says("A rope."))
	room.Write(ana, tag+" what do I need?")
	chatter(room, "granite")
	stands(t, room, ready)

	model.Next(aitest.Says("I do!\n\nWhich wall?"))

	said := room.Advance(time.Minute)
	if len(said.Messages) != 2 || said.Text() != "I do!\nWhich wall?" {
		t.Fatalf("the bot said %+v, want two messages", said.Messages)
	}

	heard := model.Heard()
	expectPart(t, heard.Last(), "10:00 ana: who likes granite?\n10:00 luis: granite is great")
	expectPart(t, heard.Last(), "We climb.")
	expectNoPart(t, heard.Last(), "what do I need")

	if !slices.Contains(heard.Tools, "create_poll") || slices.Contains(heard.Tools, "remember") {
		t.Errorf("the bot had the tools %v, want those that act for nobody", heard.Tools)
	}

	shown := room.Page(joining, "What it said").Rows
	if len(shown) != 1 || shown[0].Cells[1] != "I do! Which wall?" {
		t.Errorf("the page shows %v", shown)
	}

	model.Next(aitest.Says("The north one."))
	room.Reply(luis, said.Messages[1], "this one")

	turns := fmt.Sprint(model.Heard().Turns)
	expectPart(t, turns, "granite is great")
	expectNoPart(t, turns, "Say something, or say nothing")
}

func TestTheBotLooksOnceAndMaySayNothing(t *testing.T) {
	t.Parallel()

	room, model := joinedGroup(t)
	chatter(room, "granite")
	model.Next(aitest.Says("NOTHING"))
	expect(t, room.Advance(time.Minute), "")

	chatter(room, "limestone")
	stands(t, room, "Waits 15 more minutes before it looks again")

	model.Next(aitest.Says("I do."))
	expect(t, room.Advance(15*time.Minute), "I do.")
	expectNoPart(t, model.Heard().Last(), "granite")
}

func TestAFailedLookIsMadeUpFor(t *testing.T) {
	t.Parallel()

	room, model := joinedGroup(t)
	chatter(room, "granite")
	model.Next(aitest.Fails())
	expect(t, room.Advance(time.Minute), "")

	if problem := room.Page(joining, groups).Rows[0].Cells[6]; problem == "" {
		t.Error("the page does not say what went wrong")
	}

	model.Next(aitest.Says("I do."))
	expect(t, room.Advance(15*time.Minute), "I do.")
	expectPart(t, model.Heard().Last(), "granite")
}

func TestTheBotHasEnoughOfADay(t *testing.T) {
	t.Parallel()

	room, model := joinedGroup(t)

	for range 2 {
		chatter(room, "granite")
		model.Next(aitest.Says("I do."))
		expect(t, room.Advance(16*time.Minute), "I do.")
	}

	chatter(room, "granite")
	stands(t, room, "Joined in 2 times today, which is the most")
	expect(t, room.Advance(16*time.Minute), "")

	room.SkipAhead(24 * time.Hour)
	chatter(room, "granite")
	model.Next(aitest.Says("Still."))
	expect(t, room.Advance(time.Minute), "Still.")
}

func TestTheBotJoinsInOnlyWhereItWasToldTo(t *testing.T) {
	t.Parallel()

	room, model := joinedGroup(t)
	expectPart(t, situation(room, model), "without a tag")
	expectPart(t, situation(room, model), readsAlong)
	expectNoPart(t, situation(room.In(elsewhere), model), "without a tag")

	expectSaid(t, room.Press(joining, groups, "Add", "", freely), "That group is in the list already. Change it there.")

	row := room.Page(joining, groups).Rows[0].ID
	expectSaid(t, room.Press(joining, groups, "Change", row,
		`{"on": false, "every": 15, "fewest": 2, "quietFrom": 23, "quietTo": 8, "most": 2}`), "Saved.")
	chatter(room, "granite")
	stands(t, room, "Switched off")
	expect(t, room.Advance(time.Minute), "")

	expectSaid(t, room.Press(joining, groups, "Delete", row, "{}"), "Deleted.")

	if rows := room.Page(joining, groups).Rows; len(rows) != 0 {
		t.Errorf("the page still has %v", rows)
	}
}

func TestAPictureIsPartOfTheConversation(t *testing.T) {
	t.Parallel()

	room, model := joinedGroup(t)
	room.WriteImage(ana, messaging.Image{Data: []byte(png), MIME: pngType, Caption: "look"})
	room.Write(luis, "wow")

	model.Next(aitest.Says("A steep wall."), aitest.Says("That is steep."))
	expect(t, room.Advance(time.Minute), "That is steep.")
	expectPart(t, model.Heard().Last(), "ana: look [picture: A steep wall.]")
}
