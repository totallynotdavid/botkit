package assistant

import (
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
)

func TestTheModelSeesAStickerWhenItCan(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	for name, test := range map[string]struct {
		data string
		want string
	}{
		"a picture": {png + "cat", "user: <image/png cat> why?"},
		"a drawing": {`{"layers":[]}`, "user: why?\n\n(There is a sticker with this, which you cannot see.)"},
	} {
		sent := botkittest.Message{From: "ana", Sticker: &messaging.Sticker{Data: []byte(test.data)}}

		if got := room.Reply("luis", sent, botkittest.Tag+" why?").Text(); got != test.want {
			t.Errorf("%s: the model read %q, want %q", name, got, test.want)
		}
	}
}
