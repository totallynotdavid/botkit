package discord_test

import (
	"errors"
	"testing"

	"github.com/risinghq/botkit/messaging"
)

func TestADirectChatIsAChannelOfItsOwn(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	chat, err := messaging.DirectChat(t.Context(), client, at(plain))
	if err != nil {
		t.Fatal(err)
	}

	made := service.made()
	if chat != at("1") || len(made) != 1 || made[0].path != "/users/@me/channels" {
		t.Errorf("chat = %q after %+v, want the channel Discord opened", chat, made)
	}
}

func TestAMemberWhoTakesNoMessagesIsARefusal(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	_, err := client.SendText(t.Context(), at(closedDMID), "psst")

	if _, ok := errors.AsType[*messaging.RefusalError](err); !ok {
		t.Errorf("err = %v, want a refusal", err)
	}
}
