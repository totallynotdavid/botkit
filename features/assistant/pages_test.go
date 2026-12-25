package assistant

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/module"
)

// rowsOf is what a section shows, a line for each row.
func rowsOf(content module.Content) string {
	lines := make([]string, 0, len(content.Rows))

	for _, row := range content.Rows {
		cells := make([]string, 0, len(row.Cells))

		for _, cell := range row.Cells {
			if at, isTime := cell.(time.Time); isTime {
				cell = at.UTC().Format(dueLayout)
			}

			cells = append(cells, fmt.Sprint(cell))
		}

		lines = append(lines, strings.Join(cells, " | "))
	}

	return strings.Join(lines, "\n")
}

func TestTheWebsiteShowsAndChangesWhatChatsKeep(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.StartingAt(saturday))

	use(t, room, "set_timezone", `{"zone": "America/Lima"}`)
	use(t, room, "remind", `{"text": "water the plants", "minutes": 60, "every": "day"}`)
	use(t, room, "remember", `{"text": "Ana is vegan"}`)
	use(t, room, "add_to_list", `{"items": ["bread"]}`)
	room.Write("owner", "!digest daily")

	chat := fmt.Sprint(room.Page("memory", "Memories").Rows[0].Cells[1])
	since := saturday.UTC().Format(dueLayout)
	next := saturday.Add(time.Hour).UTC().Format(dueLayout)

	press := func(feature, title, label, input string) string {
		t.Helper()

		row := ""
		if input == "{}" || label == "Change" {
			row = room.Page(feature, title).Rows[0].ID
		}

		return room.Press(feature, title, label, row, input)
	}

	for _, step := range []struct {
		feature, title string
		before         string
		label, input   string
		said           string
		after          string
	}{
		{"memory", "Memories", "Ana is vegan | " + chat + " | " + since, "Forget", "{}", "Forgotten.", ""},
		{"memory", "Memories", "", "Add", `{"chat":"general","text":"Luis  sings"}`, "Saved.", "Luis sings | " + chat + " | " + since},
		{"memory", "Memories", "Luis sings | " + chat + " | " + since, "Add", `{"chat":"general","text":" "}`, "What to remember is empty.", "Luis sings | " + chat + " | " + since},
		{remindersName, "Reminders", "water the plants | ana | " + chat + " | " + next + " | every day", "Delete", "{}", "Deleted.", ""},
		{listName, "Lists", "bread | " + chat + " | Open", "Done", "{}", "Marked as done.", "bread | " + chat + " | Done"},
		{listName, "Lists", "bread | " + chat + " | Done", "Not done", "{}", "Marked as not done.", "bread | " + chat + " | Open"},
		{listName, "Lists", "bread | " + chat + " | Open", "Remove", "{}", "Removed.", ""},
		{toneName, "Tones", "", "Choose for a chat", `{"chat":"general","tone":"like a pirate"}`, "Saved.", chat + " | like a pirate"},
		{toneName, "Tones", chat + " | like a pirate", "Change", `{"tone":""}`, "Saved.", ""},
	} {
		if got := rowsOf(room.Page(step.feature, step.title)); got != step.before {
			t.Errorf("%s before %q shows %q, want %q", step.title, step.label, got, step.before)
		}

		if got := press(step.feature, step.title, step.label, step.input); got != step.said {
			t.Errorf("%q in %s said %q, want %q", step.label, step.title, got, step.said)
		}

		if got := rowsOf(room.Page(step.feature, step.title)); got != step.after {
			t.Errorf("%s after %q shows %q, want %q", step.title, step.label, got, step.after)
		}
	}

	if got := rowsOf(room.Page("digests", "Digests")); !strings.HasPrefix(got, chat+" | every day | ") {
		t.Errorf("the digests show %q", got)
	}

	press("digests", "Digests", "Stop", "{}")
	expect(t, room.Write("ana", "!digest"), "This chat has no digest. `!digest daily` or `!digest weekly` starts one.")
}

func TestTheWebsiteShowsWhoSpentTheMoney(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.StartingAt(saturday))

	room.Write("ana", botkittest.Tag+" hello")
	room.SkipAhead(48 * time.Hour)
	room.Write("luis", botkittest.Tag+" hello")
	room.Write("luis", botkittest.Tag+" hello")
	room.WriteDirect("luis", "hello")

	total := room.Page("assistant", "Spending")

	if got := total.Figures[2].Value; got != "4" {
		t.Errorf("there were %s answers, want 4", got)
	}

	days := total.Days.Bars
	if today, earlier := days[len(days)-1].Amount, days[len(days)-3].Amount; len(days) != spendingDays || earlier <= 0 || today <= earlier {
		t.Errorf("of %d days, today shows %v and two days ago %v", len(days), today, earlier)
	}

	if got := rowsOf(room.Page("assistant", "People")); !strings.HasPrefix(got, "luis | $") || !strings.HasSuffix(got, " | 3") || strings.Contains(got, "ana") {
		t.Errorf("who spent today: %q", got)
	}

	if got := rowsOf(room.Page("assistant", "Communities")); strings.Count(got, "\n") != 1 || !strings.Contains(got, "\nDirect chats | $") {
		t.Errorf("which communities spent: %q", got)
	}
}
