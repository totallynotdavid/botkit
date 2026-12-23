package assistant

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
)

// saturday is 10:00 in Lima.
var saturday = time.Date(2026, time.December, 26, 15, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a constant.

// use makes the model use a tool, and returns what it read.
func use(t *testing.T, room *botkittest.Room, tool, input string) string {
	t.Helper()

	got := room.Write("ana", botkittest.Tag+" use "+tool+" "+input).Text()

	const before = " | assistant: | user: ["

	index := strings.LastIndex(got, before)
	if index < 0 {
		t.Fatalf("the tool %s was answered with %q", tool, got)
	}

	return strings.TrimSuffix(got[index+len(before):], "]")
}

func expectText(t *testing.T, got, want string) {
	t.Helper()

	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestReminders(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.StartingAt(saturday))

	const lunch = `{"text": "call\n@luis", "at": "2026-12-26 12:30"}`

	if got := use(t, room, "remind", lunch); !strings.HasPrefix(got, "The timezone of this chat is not known.") {
		t.Errorf("a reminder without a timezone was answered with %q", got)
	}

	expectText(t, use(t, room, "set_timezone", `{"zone": "America/Lima"}`), "Saved. There it is Saturday, 26 December 2026, 10:00.")
	expectText(t, use(t, room, "remind", lunch), "Set for Saturday, 26 December 2026, 12:30 America/Lima.")
	expectText(t, use(t, room, "remind", `{"text": "stretch", "minutes": 60, "every": "week"}`),
		"Set for Saturday, 26 December 2026, 11:00 America/Lima, every week.")

	expect(t, room.Write("luis", "!reminders"), "- Saturday, 26 December 2026, 11:00 America/Lima, every week: stretch\n"+
		"- Saturday, 26 December 2026, 12:30 America/Lima: call @luis")
	expect(t, room.Write("luis", botkittest.Tag+" tell"), "(Sent Saturday, 26 December 2026, 10:00)\n"+
		"The person who writes to you now is called \"luis\". Answer in the language of their last message, even when the messages before it are in another one. The times are in America/Lima.\n\n"+
		"The reminders of this chat:\n"+
		"2. Saturday, 26 December 2026, 11:00 America/Lima, every week, for \"ana\": stretch\n"+
		"1. Saturday, 26 December 2026, 12:30 America/Lima, for \"ana\": call @luis")

	expect(t, room.Advance(59*time.Minute), "")
	expect(t, room.Advance(2*time.Minute), "⏰ @ana stretch")
	expect(t, room.Advance(2*time.Hour), "⏰ @ana call @luis")
	expect(t, room.Write("ana", "!reminders"), "- Saturday, 2 January 2027, 11:00 America/Lima, every week: stretch")

	expectText(t, use(t, room, "cancel_reminder", `{"id": 2}`), "Deleted.")
	expectText(t, use(t, room, "cancel_reminder", `{"id": 2}`), "There is no reminder 2.")
	expect(t, room.Write("ana", "!reminders"), "There are no reminders in this chat. Tag me and ask for one.")
}

func TestAReminderCountedFromNowNeedsNoTimezone(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.StartingAt(saturday))

	expect(t, room.WriteDirect("ana", `use remind {"text": "tea", "minutes": 5}`),
		`user: use remind {"text": "tea", "minutes": 5} | assistant: | user: [Set for Saturday, 26 December 2026, 15:05 UTC.]`)
	expect(t, room.Advance(6*time.Minute), "⏰ tea")
}

func TestATagSoonAfterAnAnswerContinuesItsThread(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	room.Write("ana", botkittest.Tag+" one")
	room.Advance(pause - time.Second)
	expect(t, room.Write("luis", botkittest.Tag+" two"), "user: one | assistant: user: one | user: two")
	expect(t, room.WriteDirect("ana", "three"), "user: three")
	expect(t, room.Reply("ana", botkittest.Message{From: "luis", Text: "hm"}, botkittest.Tag+" four"),
		"user: I am replying to this message:\nhm\n\nfour")

	room.Advance(pause)
	expect(t, room.Write("luis", botkittest.Tag+" five"), "user: five")
}

func TestARefusedTool(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ tool, input, want string }{
		"no timezone of that name": {"set_timezone", `{"zone": "Lima"}`, `There is no timezone "Lima". Use an IANA name, such as America/Lima.`},
		"the timezone of the host": {"set_timezone", `{"zone": "Local"}`, `There is no timezone "Local". Use an IANA name, such as America/Lima.`},
		"nothing to say":           {"remind", `{"text": " ", "minutes": 5}`, "Say what to remind them of."},
		"no time":                  {"remind", `{"text": "tea"}`, "Give either at or minutes."},
		"two times":                {"remind", `{"text": "tea", "at": "2026-12-27 10:00", "minutes": 5}`, "Give either at or minutes."},
		"a time that passed": {
			"remind", `{"text": "tea", "at": "2026-12-26T09:00"}`,
			"Saturday, 26 December 2026, 09:00 UTC has passed. It is Saturday, 26 December 2026, 15:00 now.",
		},
		"minutes ago":          {"remind", `{"text": "tea", "minutes": -5}`, "minutes goes from 1 to 527040."},
		"an unclear time":      {"remind", `{"text": "tea", "at": "noon"}`, "Write the time as in 2026-05-31 18:30."},
		"every month":          {"remind", `{"text": "tea", "minutes": 5, "every": "month"}`, `"month" is not one of: day, week.`},
		"nothing to add":       {"add_to_list", `{"items": []}`, "There is nothing to add."},
		"an empty item":        {"add_to_list", `{"items": ["milk", " "]}`, "An item is empty."},
		"an item that is none": {"change_list", `{"numbers": [7], "change": "done"}`, "The list has no items with those numbers."},
		"a poll of one option": {"poll", `{"question": "Shall we?", "options": ["yes"]}`, "A poll takes 2 to 10 options."},
		"no such tool":         {"dance", `{}`, `There is no tool called "dance".`},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room := newRoom(t, botkittest.StartingAt(saturday))
			if test.tool == "remind" {
				use(t, room, "set_timezone", `{"zone": "UTC"}`)
			}

			expectText(t, use(t, room, test.tool, test.input), test.want)
		})
	}
}

func TestAReactionCanBeTheWholeAnswer(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	got := room.Write("ana", botkittest.Tag+` use react {"emoji": "🎉"}`)
	if len(got.Messages) != 0 || got.Reaction != "🎉" {
		t.Errorf("got %+v, want only 🎉", got)
	}

	expectText(t, use(t, room, "react", `{"emoji": "🦖"}`),
		`"🦖" is not one of: 👍, 👎, ❤️, 🔥, 🎉, 👏, 🙏, 🤔, 😢, 🤣, 👀, 💯.`)
}

func TestTheListOfAChat(t *testing.T) {
	t.Parallel()

	room := newRoom(t)
	expect(t, room.Write("ana", "!list"), "The list of this chat is empty. Tag me and tell me what to add.")

	expectText(t, use(t, room, "add_to_list", `{"items": ["milk", "two\neggs", "bread"]}`), "Added.")
	expectText(t, use(t, room, "change_list", `{"numbers": [1, 2], "change": "done"}`), "Changed.")
	expectText(t, use(t, room, "change_list", `{"numbers": [2], "change": "not done"}`), "Changed.")
	expectText(t, use(t, room, "change_list", `{"numbers": [3], "change": "remove"}`), "Changed.")

	expect(t, room.Write("luis", "!list"), "✅ milk\n⬜ two eggs")
	expect(t, room.WriteDirect("ana", "!list"), "The list of this chat is empty. Tag me and tell me what to add.")

	if got := room.Write("ana", botkittest.Tag+" tell").Text(); !strings.HasSuffix(got, "The list of this chat:\n1. ✅ milk\n2. ⬜ two eggs") {
		t.Errorf("the model was told %q", got)
	}

	many := `{"items": ["x"` + strings.Repeat(`, "x"`, maxItems-2) + `]}`
	expectText(t, use(t, room, "add_to_list", many), "A list has up to 50 items. Some have to be removed first.")
	expect(t, room.Write("luis", "!list"), "✅ milk\n⬜ two eggs")
}

func TestAPoll(t *testing.T) {
	t.Parallel()

	got := newRoom(t).Write("ana", botkittest.Tag+` use poll {"question": "When?", "options": ["Friday", "Saturday"]}`)
	if len(got.Messages) != 2 || got.Messages[0].Text != "When?\n1. Friday\n2. Saturday" ||
		!strings.HasSuffix(got.Messages[1].Text, "[Sent.]") {
		t.Errorf("the bot said %q", got.Text())
	}
}

func TestARepeatedReminderKeepsItsHourWhenTheClocksChange(t *testing.T) {
	t.Parallel()

	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}

	first := time.Date(2026, time.March, 27, 9, 0, 0, 0, madrid)
	daily := reminder{days: 1, zone: madrid, first: first}

	// The clocks change on the 29th.
	if got, want := daily.after(first.AddDate(0, 0, 2)), time.Date(2026, time.March, 30, 9, 0, 0, 0, madrid); !got.Equal(want) {
		t.Errorf("the next one is at %s, want %s", got, want)
	}
}

// broken is a service that sends nothing while it is down.
type broken struct {
	messaging.Transport

	down bool
	sent []string
}

var errDown = errors.New("the service is down")

func (b *broken) SendText(_ context.Context, _ messaging.Address, text string) (messaging.Sent, error) {
	if b.down {
		return messaging.Sent{}, errDown
	}

	b.sent = append(b.sent, text)

	return messaging.Sent{}, nil
}

// databaseOf is a database with only the tables of schema.
func databaseOf(t *testing.T, schema string) *sql.DB {
	t.Helper()

	database, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		err := database.Close()
		if err != nil {
			t.Error(err)
		}
	})

	_, err = database.ExecContext(t.Context(), schema)
	if err != nil {
		t.Fatal(err)
	}

	return database
}

func remindersOf(t *testing.T, one reminder) reminders {
	t.Helper()

	kept := reminders{database: databaseOf(t, remindersSchema)}

	err := kept.putBack(t.Context(), &one)
	if err != nil {
		t.Fatal(err)
	}

	return kept
}

func TestAReminderThatCouldNotBeSentIsTriedAgain(t *testing.T) {
	t.Parallel()

	for name, days := range map[string]int{"once": 0, "every day": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service := &broken{down: true}
			kept := remindersOf(t, reminder{
				id: 1, chat: "general", text: "tea", days: days, zone: time.UTC, first: saturday, next: saturday,
			})

			err := kept.sendDue(t.Context(), service, saturday)
			if !errors.Is(err, errDown) {
				t.Errorf("sendDue() error = %v, want %v", err, errDown)
			}

			service.down = false

			for range 2 {
				err = errors.Join(err, kept.sendDue(t.Context(), service, saturday.Add(time.Hour)))
			}

			if !errors.Is(err, errDown) || strings.Count(err.Error(), "\n") > 0 {
				t.Errorf("a later run failed: %v", err)
			}

			expectText(t, strings.Join(service.sent, "|"), "⏰ 2026-12-26 15:00 tea")

			left, err := kept.of(t.Context(), "general")
			if err != nil || len(left) != days {
				t.Errorf("%d reminders are left, want %d; error %v", len(left), days, err)
			}
		})
	}
}

func TestAReminderIsDroppedWhenItIsTooLate(t *testing.T) {
	t.Parallel()

	service := &broken{}
	kept := remindersOf(t, reminder{id: 1, chat: "general", text: "tea", zone: time.UTC, first: saturday, next: saturday})

	err := kept.sendDue(t.Context(), service, saturday.Add(maxLate+time.Minute))
	if !errors.Is(err, errTooLate) || len(service.sent) != 0 {
		t.Errorf("sendDue() error = %v, want %v; it sent %q", err, errTooLate, service.sent)
	}
}
