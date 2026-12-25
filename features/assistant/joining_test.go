package assistant

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/module"
)

// joinIn is what the model says in a chat where nobody tagged it. It names the
// tools that it has, unless what people wrote asks for something else.
func joinIn(question asked) string {
	switch heard := question.last(); {
	case strings.Contains(heard, "boring"):
		return "**" + nothing + "**"
	case strings.Contains(heard, "party"):
		return "I like parties, @ana.\n\nWho brings\nthe cake?"
	case strings.Contains(heard, "pirates"):
		return heard
	default:
		names := make([]string, 0, len(question.Tools))
		for _, tool := range question.Tools {
			names = append(names, tool.Name)
		}

		return "tools: " + strings.Join(names, " ")
	}
}

// newTides has a tool that the bot may use when nobody asked.
func newTides(context.Context, module.Host) (module.Module, error) {
	return module.Module{Tools: []module.Tool{{
		Name: "read_tides", Description: "Look up the tides.", Place: module.InBoth, Unasked: true,
		Run: module.Takes(func(context.Context, module.Request, struct{}) (string, error) { return "High.", nil }),
	}}}, nil
}

// joiningIn is a room at 10:00 of a Saturday where the bot joins in.
func joiningIn(t *testing.T) *botkittest.Room {
	t.Helper()

	room := newRoom(t, botkittest.StartingAt(saturday))

	expect(t, room.Write("owner", "!joining on"), zoneUnknown)
	use(t, room, "set_timezone", `{"zone": "America/Lima"}`)

	if got := room.Write("owner", "!joining on").Text(); !strings.HasPrefix(got, "From now on I read along here") {
		t.Fatalf("joining in was started with %q", got)
	}

	return room
}

// talk writes count messages that hold text.
func talk(room *botkittest.Room, count int, text string) {
	for number := range count {
		room.Write("ana", fmt.Sprintf("%s %d", text, number))
	}
}

func TestTheBotJoinsInAndIsAnswered(t *testing.T) {
	t.Parallel()

	room := joiningIn(t)

	talk(room, 7, "party")
	room.Write("ana", botkittest.Tag+" hello")
	expect(t, room.Advance(2*joinEvery), "")

	room.Write("luis", "party tonight")

	said := room.Advance(2 * joinEvery)
	expect(t, said, "I like parties, ana.\nWho brings\nthe cake?")

	got := room.Reply("luis", said.Messages[1], "me").Text()
	if !strings.HasPrefix(got, "user: "+unasked.Kept("# Saturday, 26 December 2026\n10:00 ana: party 0\n")) || strings.Contains(got, "hello") ||
		!strings.HasSuffix(got, "10:02 luis: party tonight\n | assistant: I like parties, ana.\n\nWho brings\nthe cake? | user: me") {
		t.Errorf("the answer continued %q", got)
	}
}

func TestWhenTheBotStaysSilent(t *testing.T) {
	t.Parallel()

	const joins = "tools:"

	for name, step := range map[string]struct {
		talk func(room *botkittest.Room)
		want string
	}{
		"enough was said":     {func(room *botkittest.Room) { talk(room, 8, "tea") }, joins},
		"too little was said": {func(room *botkittest.Room) { talk(room, 7, "tea") }, ""},
		"nothing to add":      {func(room *botkittest.Room) { talk(room, 8, "boring") }, ""},
		"it just looked": {func(room *botkittest.Room) {
			talk(room, 8, "boring")
			room.Advance(2 * joinEvery)
			talk(room, 8, "tea")
		}, ""},
		"it looked long ago": {func(room *botkittest.Room) {
			talk(room, 8, "boring")
			room.Advance(91 * time.Minute)
			talk(room, 8, "tea")
		}, joins},
		"the talk is over": {func(room *botkittest.Room) {
			talk(room, 7, "tea")
			room.Advance(3 * time.Hour)
			talk(room, 7, "tea")
		}, ""},
		"it is night": {func(room *botkittest.Room) {
			room.Advance(13 * time.Hour)
			talk(room, 8, "tea")
		}, ""},
		"it is early": {func(room *botkittest.Room) {
			room.Advance(21*time.Hour + 30*time.Minute)
			talk(room, 8, "tea")
		}, ""},
		"it said enough today": {func(room *botkittest.Room) {
			for range unasked.Usual().Most {
				talk(room, 8, "tea")
				room.Advance(91 * time.Minute)
			}

			talk(room, 8, "tea")
		}, ""},
		"a new day": {func(room *botkittest.Room) {
			for range unasked.Usual().Most {
				talk(room, 8, "tea")
				room.Advance(91 * time.Minute)
			}

			room.Advance(18 * time.Hour)
			talk(room, 8, "tea")
		}, joins},
		"it was ended": {func(room *botkittest.Room) {
			talk(room, 8, "tea")
			room.Write("owner", "!joining off")
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room := joiningIn(t)
			step.talk(room)

			got := room.Advance(2 * joinEvery).Text()
			if !strings.HasPrefix(got, step.want) || (step.want == "") != (got == "") {
				t.Errorf("the bot said %q, want %q", got, step.want)
			}
		})
	}
}

func TestJoiningInUsesOnlyHarmlessTools(t *testing.T) {
	t.Parallel()

	room := joiningIn(t)
	talk(room, 8, "tea")

	expect(t, room.Advance(2*joinEvery), "tools: read_tides")
}

func TestOnlyManagersLetTheBotJoinIn(t *testing.T) {
	t.Parallel()

	room := joiningIn(t)

	if got := room.Write("ana", "!joining off").Text(); strings.HasPrefix(got, "I no longer") {
		t.Errorf("a member ended it: %q", got)
	}

	expect(t, room.Write("ana", "!joining"), "I read along here and join in now and then. `!joining off` ends it.")
	expect(t, room.Write("owner", "!joining off"), "I no longer read along here, and I only answer when someone tags me.")
	expect(t, room.Write("ana", "!joining"), "I only answer here when someone tags me. `!joining on` lets me join in now and then.")
}

func TestTheWebsiteChangesHowTheBotJoinsIn(t *testing.T) {
	t.Parallel()

	room := joiningIn(t)

	const title = "Joining in"

	press := func(label, input, want string) {
		t.Helper()

		if got := room.Press(joiningName, title, label, room.Page(joiningName, title).Rows[0].ID, input); got != want {
			t.Errorf("%s said %q, want %q", label, got, want)
		}
	}

	press("Change", `{"every":5,"fewest":2,"quietFrom":0,"quietTo":0,"most":1}`, "The minutes between two looks must be from 15 to 1440.")
	press("Change", `{"every":15,"fewest":2,"quietFrom":0,"quietTo":0,"most":1,"note":"We  love pirates"}`, "Saved.")

	if got := rowsOf(room.Page(joiningName, title)); !strings.HasSuffix(got, " | Every 15 minutes | 2 messages | Never | 1 a day | We love pirates") {
		t.Errorf("the page shows %q", got)
	}

	talk(room, 2, "tea")

	if got := room.Advance(2 * joinEvery).Text(); !strings.HasSuffix(got, "say about this chat: We love pirates") {
		t.Errorf("the model was told %q", got)
	}

	press("Stop", "{}", "Stopped.")
	expect(t, room.Write("ana", "!joining"), "I only answer here when someone tags me. `!joining on` lets me join in now and then.")
}
