package lighthouse_test

import (
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/lighthouse"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func players() []string { return []string{"ana", "ben", "cam", "dee"} }

// How long a phase waits for those who have not acted.
const (
	nightLasts = 2 * time.Minute
	dayLasts   = 5 * time.Minute
)

func room(t *testing.T) *botkittest.Room {
	t.Helper()

	return botkittest.NewServer(t, botkit.Bot{
		Name: "lighthouse", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{lighthouse.New},
	})
}

// sail starts a game of four and returns what the bot said then.
func sail(t *testing.T, harbour *botkittest.Room) botkittest.Answer {
	t.Helper()

	invite := harbour.Write("ana", "!lighthouse").Messages[1]
	for _, name := range players()[1:] {
		harbour.Tap(name, invite, "Come aboard")
	}

	return harbour.Tap("ana", invite, "Set sail")
}

// sentTo is the one message of answer to chat that contains text.
func sentTo(t *testing.T, answer botkittest.Answer, chat, text string) botkittest.Message {
	t.Helper()

	for _, message := range answer.Messages {
		if message.To == chat && strings.Contains(message.Text, text) {
			return message
		}
	}

	t.Fatalf("nothing to %s with %q in %+v", chat, text, answer.Messages)

	return botkittest.Message{}
}

// parts finds who was dealt what.
func parts(t *testing.T, dealt botkittest.Answer) (wrecker, lookout string, keepers []string) {
	t.Helper()

	for _, name := range players() {
		switch told := sentTo(t, dealt, name, "You are").Text; {
		case strings.Contains(told, "a wrecker"):
			wrecker = name
		case strings.Contains(told, "the lookout"):
			lookout = name
		default:
			keepers = append(keepers, name)
		}
	}

	return wrecker, lookout, keepers
}

// button is the label of the button of message for the player name.
func button(t *testing.T, message botkittest.Message, name string) string {
	t.Helper()

	for _, each := range message.Buttons {
		if strings.HasSuffix(each.Label, " "+name) {
			return each.Label
		}
	}

	t.Fatalf("no button for %s under %q: %+v", name, message.Text, message.Buttons)

	return ""
}

func TestTheKeepersWinWhenTheyPutTheWreckerAshore(t *testing.T) {
	t.Parallel()

	harbour := room(t)
	dealt := sail(t, harbour)
	wrecker, lookout, keepers := parts(t, dealt)

	watch := sentTo(t, dealt, lookout, "Who do you watch")

	seen := harbour.Tap(lookout, watch, button(t, watch, wrecker))
	sentTo(t, seen, lookout, wrecker+" is a wrecker.")

	prey := sentTo(t, dealt, wrecker, "Who do you lead")
	morning := harbour.Tap(wrecker, prey, button(t, prey, keepers[0]))
	asked := sentTo(t, morning, "general", keepers[0]+" did not come back")

	harbour.Tap(wrecker, asked, button(t, asked, lookout))
	harbour.Tap(lookout, asked, button(t, asked, wrecker))
	end := harbour.Tap(keepers[1], asked, button(t, asked, wrecker))

	sentTo(t, end, "general", "the keepers win")
}

func TestTheWreckersWinWhileTheHarbourSleeps(t *testing.T) {
	t.Parallel()

	harbour := room(t)
	dealt := sail(t, harbour)
	wrecker, _, keepers := parts(t, dealt)

	sentTo(t, harbour.Advance(nightLasts), "general", "Nobody was lost")

	dusk := harbour.Advance(dayLasts)
	sentTo(t, dusk, "general", "nobody goes ashore")

	prey := sentTo(t, dusk, wrecker, "Who do you lead")
	harbour.Tap(wrecker, prey, button(t, prey, keepers[0]))
	sentTo(t, harbour.Advance(nightLasts), "general", keepers[0]+" did not come back")

	prey = sentTo(t, harbour.Advance(dayLasts), wrecker, "Who do you lead")
	harbour.Tap(wrecker, prey, button(t, prey, keepers[1]))
	sentTo(t, harbour.Advance(nightLasts), "general", "the wreckers win. The wreckers were "+wrecker)
}

func TestAPlayerWhoTakesNoPrivateMessagesStaysOut(t *testing.T) {
	t.Parallel()

	harbour := room(t)
	harbour.CloseDirect("ben")
	harbour.Write("ana", "!lighthouse")

	refused := harbour.Write("ben", "!aboard")
	if !strings.Contains(refused.Text(), "can't write to you in private") {
		t.Errorf("answer = %q, want a refusal", refused.Text())
	}

	start := harbour.Write("ana", "!sail")
	if !strings.Contains(start.Text(), "Aboard now: 1.") {
		t.Errorf("answer = %q, want one player", start.Text())
	}
}

func TestAGameRefusesWhatDoesNotFit(t *testing.T) {
	t.Parallel()

	harbour := room(t)
	dealt := sail(t, harbour)
	wrecker, _, keepers := parts(t, dealt)

	for _, refused := range []struct{ answer, want string }{
		{harbour.Write("ana", "!lighthouse").Text(), "game"},
		{harbour.Write("eve", "!aboard").Text(), "No game is taking players"},
		{harbour.Write(wrecker, "!wreck 1").Text(), "direct message"},
		{harbour.WriteDirect(keepers[0], "!wreck 1").Text(), "not your part"},
		{harbour.Write(keepers[0], "!accuse 1").Text(), "not the time"},
		{harbour.Write("eve", "!abandon").Text(), ""},
	} {
		if !strings.Contains(refused.answer, refused.want) {
			t.Errorf("answer = %q, want %q", refused.answer, refused.want)
		}
	}
}
