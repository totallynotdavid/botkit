package assistant

import (
	"testing"

	"github.com/risinghq/botkit/botkittest"
)

func TestTheModelRemembersWhatItDid(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	// A reaction is an answer without a message.
	room.Write("ana", botkittest.Tag+` use react {"emoji": "🎉"}`)
	use(t, room, "add_to_list", `{"items": ["milk"]}`)

	expect(t, room.Write("ana", botkittest.Tag+" done?"),
		`user: use react {"emoji": "🎉"} | assistant: | user: [Reacted.] | `+
			`user: use add_to_list {"items": ["milk"]} | assistant: | user: [Added.] | assistant: `+
			`user: use react {"emoji": "🎉"} | assistant: | user: [Reacted.] | user: use add_to_list {"items": ["milk"]} | assistant: | user: [Added.] | user: done?`)
}

func TestTheModelKnowsWhoAskedWhat(t *testing.T) {
	t.Parallel()

	room := newRoom(t)
	room.Write("ana", botkittest.Tag+" one")

	expect(t, room.Write("luis", botkittest.Tag+" who?"), `"ana") "luis")`)
}
