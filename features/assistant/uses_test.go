package assistant

import (
	"encoding/json"
	"strings"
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

func TestAThreadKeepsTheStartOfALongUse(t *testing.T) {
	t.Parallel()

	long := toolUse{
		Input: json.RawMessage(`{"text": "` + strings.Repeat("a", maxUsedInput) + `"}`), Result: strings.Repeat("ñ", maxUsedResult+1),
	}

	encoded, err := encodeUses([]toolUse{long})
	if err != nil {
		t.Fatal(err)
	}

	kept, err := decodeUses(encoded)
	if err != nil {
		t.Fatal(err)
	}

	if string(kept[0].Input) != "{}" || !strings.HasPrefix(kept[0].Result, strings.Repeat("ñ", maxUsedResult)+"\n(The rest") {
		t.Errorf("kept %+v", kept)
	}
}

func TestTheModelKnowsWhoAskedWhat(t *testing.T) {
	t.Parallel()

	room := newRoom(t)
	room.Write("ana", botkittest.Tag+" one")

	expect(t, room.Write("luis", botkittest.Tag+" who?"), `"ana") "luis")`)
}
