package telegram_test

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit/messaging"
)

func TestButtonsAreSentUnderTheText(t *testing.T) {
	t.Parallel()

	service := connected(t)

	err := service.client.SendButtons(t.Context(), group, "Pick one.",
		[]messaging.Button{{Label: "Join", Command: "!join"}})
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("sendMessage")
	want := `{"inline_keyboard":[[{"text":"Join","callback_data":"!join"}]]}`

	if len(sent) != 1 || strings.TrimSpace(sent[0].fields["reply_markup"]) != want {
		t.Errorf("sent %+v, want the keyboard %s", sent, want)
	}
}

// pressJoin is Ana pressing a button of the bot that runs !join.
func pressJoin(t *testing.T, service *service) messaging.Message {
	t.Helper()

	event := service.receive(object{"callback_query": object{
		"id": "q1", "from": person(11, "Ana", "ana_p"), "data": "!join",
		"message": fromAna(object{"from": person(900, "Kit", "kit_bot"), "text": "Pick one."}),
	}})

	received, ok := event.(messaging.MessageReceived)
	if !ok {
		t.Fatalf("event = %#v, want a message", event)
	}

	return received.Message
}

func TestAPressArrivesAsTheCommandAndItsMarkAnswersIt(t *testing.T) {
	t.Parallel()

	service := connected(t)

	msg := pressJoin(t, service)

	want := [...]any{"!join", true, messaging.Address("11@telegram"), group}
	if got := [...]any{msg.Text, msg.Pressed, msg.User, msg.Chat}; got != want {
		t.Errorf("text, pressed, user and chat = %v, want %v", got, want)
	}

	for _, emoji := range []string{"✅", "❌"} {
		err := service.client.React(t.Context(), msg, emoji)
		if err != nil {
			t.Fatal(err)
		}
	}

	answers := service.sent("answerCallbackQuery")
	if len(answers) == 0 || answers[0].fields["callback_query_id"] != "q1" || answers[0].fields["text"] != "✅" {
		t.Errorf("answered %+v, want the press marked", answers)
	}

	if len(service.sent("setMessageReaction")) != 0 {
		t.Error("the panel got a reaction")
	}
}
