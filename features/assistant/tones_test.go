package assistant

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
)

func TestAChatChoosesHowTheBotSounds(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	// The stand-in for the model answers "tell" with what it was told of the chat.
	situationNow := func() string { return room.Write("ana", botkittest.Tag+" tell").Text() }

	expect(t, room.Write("ana", "!tone"), "I sound as usual here. `!tone informal, with dry humour` changes it.")

	if got := room.Write("ana", "!tone like a pirate").Text(); strings.Contains(got, "pirate") {
		t.Errorf("a member changed how the bot sounds in the group: %q", got)
	}

	if got := use(t, room, "set_tone", `{"tone": "like a pirate"}`); strings.Contains(got, "pirate") {
		t.Errorf("a member changed how the bot sounds with the AI: %q", got)
	}

	if got := situationNow(); strings.Contains(got, sounding) {
		t.Errorf("the model was told of a tone that nobody could choose: %q", got)
	}

	expect(t, room.Write("owner", "!tone like a  pirate"), "From now on I sound like this here: like a pirate")
	expect(t, room.Write("ana", "!tone"), "How I sound here: like a pirate\n`!tone off` ends it.")

	if got := situationNow(); !strings.Contains(got, sounding+"like a pirate") {
		t.Errorf("the model was not told how to sound: %q", got)
	}

	expect(t, room.Write("owner", "!tone "+strings.Repeat("a", maxTone+1)), "A tone has at most 300 characters.")
	expect(t, room.Write("owner", "!tone off"), usualTone)

	if got := situationNow(); strings.Contains(got, sounding) {
		t.Errorf("the model was told of a tone that ended: %q", got)
	}
}
