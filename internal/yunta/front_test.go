package yunta_test

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
)

func TestTheFrontPageSaysWhatTheBotDoesNow(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited(), botkittest.Setting("YUNTA_CHIP_IN", "Coffee: https://coffee.example/yunta. <3"))

	page := room.Front()
	expectPart(t, page, "<b>347</b>")
	expectPart(t, page, "<dt>Polls</dt>")
	expectPart(t, page, `>Coffee: <a href="https://coffee.example/yunta">coffee.example/yunta</a`)
	expectPart(t, page, `. &lt;3</p>`)
	// It needs a key that this bot does not have.
	expectNoPart(t, page, "<dt>Sticker drawing</dt>")
	expectNoPart(t, page, "What gets built next")

	support(room, "Luis", "luis", "4")
	support(room, "Carmen", "rosa", "1")

	for _, title := range []string{"Games", "<Maps>", "Songs"} {
		opens(room, title)
	}

	tell(room, model, "rosa", vote, `{"number": 1}`)
	tell(room, model, "luis", vote, `{"number": 2}`)
	room.Press(roadmapPage, openItems, "Shipped", "3", nothing)
	room.Switch("polls", false)

	page = room.Front()
	expectNoPart(t, page, "<dt>Polls</dt>")
	expectPart(t, page, "Built last")
	expectPart(t, page, "<li>Songs</li>")

	first, second := strings.Index(page, "<b>&lt;Maps&gt;</b>"), strings.Index(page, "<b>Games</b>")
	if first < 0 || second < first {
		t.Errorf("Maps is at %d and Games at %d, want the most wanted first", first, second)
	}

	expectPart(t, page[second:], "width: 25%")
	// Supporters agreed to be named in the chats, not on the web.
	expectNoPart(t, page, "Carmen")

	room.Switch(roadmapPage, false)
	expectNoPart(t, room.Front(), "Built last")
}
