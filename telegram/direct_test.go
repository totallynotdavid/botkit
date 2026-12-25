package telegram_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/risinghq/botkit/messaging"
)

func TestAPersonWhoNeverWroteToTheBotIsARefusal(t *testing.T) {
	t.Parallel()

	service := connected(t)
	service.answer("sendMessage", func(call) object {
		return refuse(http.StatusForbidden, "Forbidden: bot can't initiate conversation with a user")
	})

	_, err := service.client.SendText(t.Context(), "11@telegram", "psst")

	if _, ok := errors.AsType[*messaging.RefusalError](err); !ok {
		t.Errorf("err = %v, want a refusal", err)
	}
}
