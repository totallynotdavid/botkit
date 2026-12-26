package azumi_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
)

const (
	luis = "luis"
	done = "done"

	// elsewhere is another chat with the same members.
	elsewhere = "announcements"

	bankCall = "Ana, call the bank."
)

// calls is the model using tool, with its input as JSON.
func calls(tool, input string) aitest.Step {
	var fields map[string]any

	err := json.Unmarshal([]byte(input), &fields)
	if err != nil {
		panic(err)
	}

	return aitest.Calls(tool, fields)
}

// tell writes to the bot, which uses tool once. It returns what the tool said to
// the model.
func tell(room *botkittest.Room, model *aitest.Model, from, tool, input string) string {
	model.Next(calls(tool, input), aitest.Says(done))
	room.Write(from, tag+" please")

	return model.Heard().Last()
}

// remind has ana set a reminder to call the bank, with when as the rest of the
// input of the tool.
func remind(room *botkittest.Room, model *aitest.Model, when string) string {
	return tell(room, model, ana, "set_reminder", `{"task": "Tell Ana to call the bank", `+when+`}`)
}

// situation is what the bot knows when someone writes in room.
func situation(room *botkittest.Room, model *aitest.Model) string {
	model.Next(aitest.Says(done))
	room.Write(ana, tag+" hello")

	return model.Heard().Situation
}

func expectPart(t *testing.T, text, want string) {
	t.Helper()

	if !strings.Contains(text, want) {
		t.Errorf("%q does not have %q", text, want)
	}
}

func expectNoPart(t *testing.T, text, unwanted string) {
	t.Helper()

	if strings.Contains(text, unwanted) {
		t.Errorf("%q has %q", text, unwanted)
	}
}

func TestAMemoryReachesItsChatOrEveryChat(t *testing.T) {
	t.Parallel()

	const (
		here  = "Ana is vegan"
		there = "Luis lives in Cusco"
	)

	room, model := newGroup(t, unlimited())
	other := room.In(elsewhere)

	expectPart(t, tell(room, model, ana, "remember", `{"text": "Ana is vegan"}`), "Saved as [1], for this chat.")
	expectPart(t, tell(room, model, luis, "remember", `{"text": "Luis lives in Cusco", "scope": "everywhere"}`),
		"Saved as [2], for everywhere.")

	known := situation(room, model)
	expectPart(t, known, here)
	expectPart(t, known, there)

	known = situation(other, model)
	expectNoPart(t, known, here)
	expectPart(t, known, there)

	expectPart(t, tell(other, model, ana, "forget", `{"number": 1}`), "You remember nothing with the number 1 here.")
	expectPart(t, tell(other, model, ana, "forget", `{"number": 2}`), "Forgot: "+there)

	known = situation(room, model)
	expectPart(t, known, here)
	expectNoPart(t, known, there)
}

func TestTheOperatorForgetsAMemory(t *testing.T) {
	t.Parallel()

	const (
		feature = "memory"
		title   = "Memories"
	)

	room, model := newGroup(t, unlimited())
	tell(room, model, ana, "remember", `{"text": "one thing"}`)
	tell(room, model, ana, "remember", `{"text": "another thing"}`)

	room.Press(feature, title, "Forget", "1", `{}`)

	if rows := room.Page(feature, title).Rows; len(rows) != 1 || rows[0].Cells[0] != "another thing" {
		t.Errorf("the page shows %v", rows)
	}

	room.Press(feature, title, "Clear all", "", `{}`)
	expectPart(t, situation(room, model), "You remember nothing about this chat yet.")
}

func TestAGroupChoosesHowTheBotSounds(t *testing.T) {
	t.Parallel()

	const pirate = "like a pirate"

	room, model := newGroup(t, unlimited())

	tell(room, model, ana, "set_tone", `{"tone": "like a pirate"}`)
	expectNoPart(t, situation(room, model), pirate)

	expectPart(t, tell(room, model, "owner", "set_tone", `{"tone": "like a pirate"}`), pirate)
	expectPart(t, situation(room, model), pirate)
	expectNoPart(t, situation(room.In(elsewhere), model), pirate)
}

func TestAChatHasOneChecklist(t *testing.T) {
	t.Parallel()

	const complete = "complete_tasks"

	room, model := newGroup(t, unlimited())
	other := room.In(elsewhere)

	expectPart(t, tell(room, model, ana, "add_tasks", `{"items": ["buy bread", "call Luis"]}`),
		"Added: [1] buy bread; [2] call Luis")
	expectPart(t, tell(room, model, luis, complete, `{"numbers": [1]}`), "Done: [1] buy bread")

	known := situation(room, model)
	expectPart(t, known, "⬜ [2] call Luis")
	expectPart(t, known, "✅ [1] buy bread (done by luis)")

	expectPart(t, situation(other, model), "The checklist of this chat is empty.")
	expectPart(t, tell(other, model, ana, complete, `{"numbers": [2]}`), "None of these is an open item of this chat.")

	expectPart(t, tell(room, model, ana, complete, `{"numbers": [1], "undo": true}`), "Open again: [1] buy bread")
	tell(room, model, ana, complete, `{"numbers": [2]}`)
	expectPart(t, tell(room, model, ana, "remove_tasks", `{"done": true}`), "Removed: [2] call Luis")

	known = situation(room, model)
	expectPart(t, known, "⬜ [1] buy bread")
	expectNoPart(t, known, "call Luis")
}

func TestAReactionGoesToEitherMessage(t *testing.T) {
	t.Parallel()

	const (
		react     = "react"
		onEarlier = `{"emoji": "🎉", "target": "the one they replied to"}`
	)

	room, model := newGroup(t, unlimited())
	earlier := botkittest.Message{ID: "earlier", From: luis, Text: said}

	model.Next(calls(react, onEarlier), aitest.Nothing())

	got := room.Reply(ana, earlier, tag+" celebrate")
	if got.Reaction != "🎉" || got.ReactedTo != earlier.ID {
		t.Errorf("the bot left %q on %q", got.Reaction, got.ReactedTo)
	}

	model.Next(calls(react, `{"emoji": "👀", "target": "their message"}`), aitest.Nothing())

	got = room.Write(ana, tag+" look")
	if got.Reaction != "👀" || got.ReactedTo == earlier.ID || len(got.Messages) != 0 {
		t.Errorf("the bot left %q on %q and said %q", got.Reaction, got.ReactedTo, got.Text())
	}

	expectPart(t, tell(room, model, ana, react, onEarlier), "Their message replies to no other message.")
}

func TestAReminderRunsOnceWithTheConversationAndTheTools(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, time.March, 5, 9, 0, 0, 0, time.UTC)
	room, model := newGroup(t, botkittest.StartingAt(start), unlimited())

	expectPart(t, remind(room, model, `"at": "2027-03-05 10:30"`), "Set for Friday, 5 March 2027, 10:30.")
	expect(t, room.Advance(89*time.Minute), "")

	model.Next(aitest.Says(bankCall))
	expect(t, room.Advance(2*time.Minute), bankCall)

	heard := model.Heard()
	if len(heard.Turns) < 3 || len(heard.Tools) == 0 {
		t.Errorf("the reminder ran with the turns %v and the tools %v", heard.Turns, heard.Tools)
	}

	expectPart(t, heard.Last(), "Tell Ana to call the bank")
	expect(t, room.Advance(time.Hour), "")
	expectPart(t, situation(room, model), "No reminder is set in this chat.")
}

func TestARepeatedReminderRunsAsOftenAsAsked(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t)
	remind(room, model, `"minutes": 10, "every": 60, "times": 2`)

	model.Next(aitest.Says("first"), aitest.Says("second"))

	expect(t, room.Advance(11*time.Minute), "first")
	expect(t, room.Advance(58*time.Minute), "")
	expect(t, room.Advance(2*time.Minute), "second")
	expect(t, room.Advance(3*time.Hour), "")
}

func TestTheBotSaysHowOftenAReminderRepeats(t *testing.T) {
	t.Parallel()

	for minutes, want := range map[int]string{90: ", every 90 minutes.", 120: ", every 2 hours.", 1440: ", every day."} {
		room, model := newGroup(t)
		expectPart(t, remind(room, model, fmt.Sprintf(`"minutes": 10, "every": %d`, minutes)), want)
	}
}

func TestAReminderThatFailedRunsAgain(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t)
	remind(room, model, `"minutes": 5`)

	model.Next(aitest.Fails(), aitest.Says(bankCall))

	expect(t, room.Advance(6*time.Minute), "")
	expect(t, room.Advance(10*time.Minute), bankCall)
	expect(t, room.Advance(time.Hour), "")
}

func TestAReminderWaitsWhileTheFeatureIsOff(t *testing.T) {
	t.Parallel()

	const feature = "reminders"

	room, model := newGroup(t)
	remind(room, model, `"minutes": 5`)

	room.Switch(feature, false)
	expect(t, room.Advance(time.Hour), "")

	model.Next(aitest.Says(bankCall))
	room.Switch(feature, true)
	expect(t, room.Advance(time.Minute), bankCall)
}

func TestPeopleCancelOnlyTheirOwnReminder(t *testing.T) {
	t.Parallel()

	const cancel = "cancel_reminder"

	room, model := newGroup(t, unlimited())
	remind(room, model, `"minutes": 5`)

	expectPart(t, tell(room, model, luis, cancel, `{}`), "They have no reminder in this chat.")
	expectPart(t, tell(room, model, ana, cancel, `{}`), "Canceled.")
	expect(t, room.Advance(time.Hour), "")
}

func TestAReminderNeedsATimeToCome(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, time.March, 5, 9, 0, 0, 0, time.UTC)
	room, model := newGroup(t, botkittest.StartingAt(start), unlimited())

	for when, want := range map[string]string{
		`"at": "2027-03-05 08:00"`:               "That time has passed. It is Friday, 5 March 2027, 09:00 now.",
		`"at": "tomorrow"`:                       "Write the time as in 2026-05-31 18:30.",
		`"at": "2027-03-05 10:00", "minutes": 5`: "Give either at or minutes.",
		`"at": "2037-03-05 10:00"`:               "That is more than 5 years away.",
		`"minutes": 5, "every": 1`:               "A reminder repeats every 5 minutes or more",
		`"minutes": 5, "times": 3`:               "times goes from 1 to 10000, and only with every.",
	} {
		expectPart(t, remind(room, model, when), want)
	}
}

func TestTheUsageReportCountsEveryAnswer(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, time.March, 5, 9, 0, 0, 0, time.UTC)
	room, model := newGroup(t, botkittest.StartingAt(start), unlimited())

	situation(room, model)
	room.SkipAhead(24 * time.Hour)
	situation(room, model)

	report := tell(room, model, ana, "check_usage", `{}`)
	expectPart(t, report, "Today: 1 call, 2 tokens (1 read, 0 of them from the cache, 1 written), under $0.01")
	expectPart(t, report, "Last 7 days: 2 calls, 4 tokens")
	expectPart(t, report, "In all: 2 calls, 4 tokens")

	if rows := room.Page("usage report", "Models").Rows; len(rows) != 1 {
		t.Errorf("the page shows %v", rows)
	}
}

func TestTheOverviewCountsWhatTheBotKeeps(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	tell(room, model, ana, "remember", `{"text":"The demo is on Friday"}`)
	tell(room, model, ana, "add_tasks", `{"items":["Book the room","Buy the cable"]}`)

	for feature, want := range map[string]string{"memory": "1", "checklist": "2", "reminders": "0"} {
		if figures := room.Glance(feature); len(figures) != 1 || figures[0].Value != want {
			t.Errorf("the overview shows %v of %s, want %s", figures, feature, want)
		}
	}

	if costs := room.Glance("usage report"); len(costs) != 3 || costs[0].Label != "Cost, today" {
		t.Errorf("the overview shows the costs %v", costs)
	}
}
