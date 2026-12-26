package tone_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/tone"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	ana   = "ana"
	owner = "owner"

	usual  = "I sound as usual here."
	pirate = "like a pirate"
	chosen = "From now on I sound like this here: " + pirate
)

// newRoom has a bot with a stand-in for its AI, which uses a tool when someone
// writes "use" to it. told is what that AI knows of the group.
func newRoom(t *testing.T, earlier ...module.New) (room *botkittest.Room, told func() string) {
	t.Helper()

	var tools module.Toolbox

	listener := func(context.Context, module.Host) (module.Module, error) {
		return module.Module{Equip: func(all module.Toolbox) { tools = all }}, nil
	}

	room = botkittest.NewServer(t, botkit.Bot{
		Name:      "parrot",
		Platforms: []messaging.Platform{discord.Platform()},
		Modules:   append(earlier, tone.New, botkittest.Puppet, listener),
	})

	return room, func() string {
		t.Helper()

		known, err := tools.Known(t.Context(), "general")
		if err != nil {
			t.Fatal(err)
		}

		return known
	}
}

func expect(t *testing.T, got, want string) {
	t.Helper()

	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func useTone(room *botkittest.Room, from, chosen string) string {
	return room.Write(from, fmt.Sprintf(`%s use set_tone {"tone": %q}`, botkittest.Tag, chosen)).Text()
}

func TestWhoManagesAGroupChoosesHowTheBotSounds(t *testing.T) {
	t.Parallel()

	room, told := newRoom(t)

	expect(t, room.Write(ana, "!tone").Text(), usual+" `!tone informal, with dry humour` changes it.")

	for how, got := range map[string]string{
		"with the command": room.Write(ana, "!tone "+pirate).Text(),
		"through the AI":   useTone(room, ana, pirate),
	} {
		if got == "" || strings.Contains(got, pirate) {
			t.Errorf("a member who chose a tone %s was told %q", how, got)
		}
	}

	expect(t, told(), "")

	expect(t, room.Write(owner, "!tone like a  pirate").Text(), chosen)
	expect(t, room.Write(ana, "!tone").Text(), "How I sound here: "+pirate+"\n`!tone off` ends it.")

	if got := told(); !strings.HasSuffix(got, pirate) {
		t.Errorf("the AI was not told how to sound: %q", got)
	}

	expect(t, room.Write(owner, "!tone "+strings.Repeat("a", 301)).Text(), "A tone has at most 300 characters.")
	expect(t, room.Write(owner, "!tone off").Text(), usual)
	expect(t, told(), "")

	expect(t, useTone(room, owner, pirate), chosen)
	expect(t, useTone(room, owner, ""), usual)
	expect(t, told(), "")
}

func TestTheOperatorChoosesTheToneOfAChat(t *testing.T) {
	t.Parallel()

	const (
		feature = "tone"
		title   = "Tones"
	)

	room, told := newRoom(t)

	expect(t, room.Press(feature, title, "Choose for a chat", "", `{"chat": "general", "tone": "like a pirate"}`), "Saved.")

	rows := room.Page(feature, title).Rows
	if len(rows) != 1 || rows[0].Cells[1] != pirate || !strings.HasSuffix(told(), pirate) {
		t.Errorf("the page shows %v and the AI knows %q", rows, told())
	}

	expect(t, room.Press(feature, title, "Change", "general", `{"tone": ""}`), "Saved.")

	if rows := room.Page(feature, title).Rows; len(rows) != 0 {
		t.Errorf("the page still shows %v", rows)
	}

	expect(t, told(), "")
}

func TestAToneOfAnOlderReleaseStays(t *testing.T) {
	t.Parallel()

	older := func(ctx context.Context, host module.Host) (module.Module, error) {
		_, err := host.Database.ExecContext(ctx, `
			CREATE TABLE assistant_tones (chat TEXT PRIMARY KEY NOT NULL, tone TEXT NOT NULL);
			INSERT INTO assistant_tones VALUES ('general', 'like a pirate')`)
		if err != nil {
			return module.Module{}, fmt.Errorf("fill the older table: %w", err)
		}

		return module.Module{}, nil
	}

	_, told := newRoom(t, older)

	if got := told(); !strings.HasSuffix(got, pirate) {
		t.Errorf("the tone is gone, the AI knows %q", got)
	}
}
