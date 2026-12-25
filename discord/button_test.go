package discord_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/risinghq/botkit/messaging"
)

// press is what Discord sends when user 3 presses a button in #general.
func press(id, command string) object {
	sent := pick(id)
	sent["type"] = 3
	sent["data"] = object{"component_type": 2, "custom_id": command}
	sent["message"] = message("9", "Pick one.")

	return sent
}

func TestButtonsAreSentInRowsOfFive(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	buttons := make([]messaging.Button, 6)
	for i := range buttons {
		buttons[i] = messaging.Button{Label: "Vote " + strconv.Itoa(i), Command: "!vote " + strconv.Itoa(i)}
	}

	err := client.SendButtons(t.Context(), at(lobbyID), "Pick one.", buttons)
	if err != nil {
		t.Fatal(err)
	}

	made := service.made()
	if len(made) != 1 || strings.Count(made[0].body, `"type":1`) != 2 || !strings.Contains(made[0].body, `"custom_id":"!vote 5"`) {
		t.Errorf("made %+v, want one message with two rows", made)
	}
}

func TestAPressIsAnsweredOnlyToWhoPressed(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, received := service.connect(t)

	service.dispatch("INTERACTION_CREATE", press("60", "!join"))

	msg := await[messaging.MessageReceived](t, received).Message
	if msg.Text != "!join" || !msg.Pressed || msg.User != at(plain) || msg.Chat != at(lobbyID) {
		t.Errorf("message = %+v, want !join pressed by user 3", msg)
	}

	for _, text := range []string{firstText, "second"} {
		_, err := client.ReplyText(t.Context(), msg, text)
		if err != nil {
			t.Fatal(err)
		}
	}

	// 64 is the flag of a message only the user sees.
	want := []call{
		// 6 acknowledges a press without showing anything, so a press that
		// nothing answers leaves no notice behind.
		{"POST", "/interactions/60/made-up/callback", `"type":6`},
		{"POST", asked, `"flags":64`},
		{"POST", asked, `"flags":64`},
	}

	made := service.made()
	if !slices.EqualFunc(made, want, func(got, want call) bool {
		return got.method == want.method && got.path == want.path && strings.Contains(got.body, want.body)
	}) {
		t.Errorf("made %+v, want %+v", made, want)
	}
}

func TestAReactionToAPressLeavesTheButtonsMessageAlone(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, received := service.connect(t)

	service.dispatch("INTERACTION_CREATE", press("61", "!claim"))

	msg := await[messaging.MessageReceived](t, received).Message

	for _, emoji := range []string{"✅", "❌"} {
		err := client.React(t.Context(), msg, emoji)
		if err != nil {
			t.Fatal(err)
		}
	}

	if made := service.made(); len(made) != 1 {
		t.Errorf("made %+v, want only the acknowledgement of the press", made)
	}
}

func TestASlashCommandIsAnsweredWithAPoll(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, received := service.connect(t, timeout())

	service.dispatch("INTERACTION_CREATE", pick("50"))

	msg := await[messaging.MessageReceived](t, received).Message

	err := client.ReplyPoll(t.Context(), msg, messaging.Poll{Question: "When?", Options: []string{"Fri", "Sat"}})
	if err != nil {
		t.Fatal(err)
	}

	made := service.made()
	if last := made[len(made)-1]; last.method != "POST" || last.path != asked || !strings.Contains(last.body, "When?") {
		t.Errorf("made %+v, want the poll as a follow-up", made)
	}
}
