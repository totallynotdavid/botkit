package yunta_test

import (
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
)

const (
	supportersPage = "supporters"
	supportersList = "Supporters"
	roadmapPage    = "roadmap"
	openItems      = "Open for votes"
	waitingItems   = "Waiting for you"

	listSupporters = "list_supporters"
	listRoadmap    = "list_roadmap"
	vote           = "vote_roadmap"
	nothing        = `{}`
)

// support adds a supporter whose vote has that weight and who is who in the chats.
func support(room *botkittest.Room, name, who, weight string) {
	room.Press(supportersPage, supportersList, "Add", "",
		`{"name": "`+name+`", "who": "`+who+`", "via": "Yape", "weight": `+weight+`, "note": "paid a month"}`)
}

// opens adds an item to the roadmap.
func opens(room *botkittest.Room, title string) {
	room.Press(roadmapPage, openItems, "Add", "", `{"title": "`+title+`"}`)
}

func TestTheBotNamesItsSupportersWithoutAmounts(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited(), botkittest.Setting("YUNTA_CHIP_IN", "Look at coffee.example/yunta"))

	expectPart(t, tell(room, model, ana, listSupporters, nothing), "Nobody yet.")
	support(room, "Luis", "+51 999-888-777, @LUIS", "4")

	got := tell(room, model, ana, listSupporters, nothing)
	expectPart(t, got, "- Luis, Yape: paid a month")
	expectNoPart(t, got, "4")
	expectPart(t, model.Heard().Rules+model.Heard().Situation, "coffee.example/yunta")

	rows := room.Page(supportersPage, supportersList).Rows
	if len(rows) != 1 || rows[0].Values["who"] != "51999888777, luis" {
		t.Fatalf("the page shows %v", rows)
	}

	room.Press(supportersPage, supportersList, "Remove", rows[0].ID, nothing)
	expectPart(t, tell(room, model, ana, listSupporters, nothing), "Nobody yet.")
}

func TestASupporterGetsMoreAnswers(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, botkittest.Setting("YUNTA_PER_MINUTE_SUPPORTERS", "2"))
	support(room, "Luis", "luis", "1")
	model.Next(aitest.Says("one"), aitest.Says("two"))

	expect(t, room.Write("luis", tag+" one"), "one")
	expect(t, room.Write("luis", tag+" two"), "two")
	expect(t, room.Write("luis", tag+" three"), "That is over your limit of 2 messages a minute. Try again in 60 seconds.")

	room.Press("limits", "People", "Set limit", "luis", `{"limit": 3}`)

	if rows := room.Page("limits", "People").Rows; len(rows) != 1 || rows[0].Cells[0] != "★ luis" || rows[0].Cells[1] != 3 {
		t.Errorf("the page shows %v", rows)
	}
}

func TestSupportersPutTheRoadmapInOrder(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	support(room, "Luis", "luis", "9")
	support(room, "Rosa", "rosa", "2")

	for _, title := range []string{"Polls", "Games", "Maps", "Songs"} {
		opens(room, title)
	}

	expectPart(t, tell(room, model, ana, vote, `{"number": 1}`), "only people who chipped in can vote")
	expectPart(t, tell(room, model, "rosa", vote, `{"number": 1}`), `"Polls" now has 2 points from 1 supporter.`)
	expectPart(t, tell(room, model, "luis", vote, `{"number": 2}`), `"Games" now has 5 points from 1 supporter.`)
	expectPart(t, tell(room, model, "luis", vote, `{"number": 2}`), `"Games" now has 5 points from 1 supporter.`)
	expectPart(t, tell(room, model, ana, listRoadmap, nothing),
		"2. Games: 5 points from 1 supporter\n1. Polls: 2 points from 1 supporter\n3. Maps: no backers yet")

	tell(room, model, "luis", vote, `{"number": 1}`)
	tell(room, model, "luis", vote, `{"number": 3}`)
	expectPart(t, tell(room, model, "luis", vote, `{"number": 4}`), "already backs 3 open items, which is the most: Polls; Games; Maps")
	expectPart(t, tell(room, model, "luis", vote, `{"number": 3}`), "Counted.")

	// A finished item gives its votes back.
	room.Press(roadmapPage, openItems, "Shipped", "2", nothing)
	expectPart(t, tell(room, model, "luis", vote, `{"number": 2}`), `"Games" is already shipped`)
	expectPart(t, tell(room, model, "luis", vote, `{"number": 4}`), "Counted.")
	expectPart(t, tell(room, model, ana, listRoadmap, nothing), "Finished last:\n- Games: 5 points from 1 supporter")
}

func TestASuggestionWaitsForTheOperator(t *testing.T) {
	t.Parallel()

	const suggest = "suggest_roadmap"

	room, model := newGroup(t, unlimited())
	support(room, "Luis", "luis", "1")

	expectPart(t, tell(room, model, ana, suggest, `{"title": "Games"}`), "only people who chipped in can suggest")
	expectPart(t, tell(room, model, "luis", suggest, `{"title": "Games", "detail": "chess"}`), "until the operator approves it")
	expectPart(t, tell(room, model, "luis", vote, `{"number": 1}`), "still waits for the operator")
	expectPart(t, tell(room, model, ana, listRoadmap, nothing), "Nothing is open for votes.")

	rows := room.Page(roadmapPage, waitingItems).Rows
	if len(rows) != 1 || rows[0].Cells[4] != "Luis" {
		t.Fatalf("the page shows %v", rows)
	}

	room.Press(roadmapPage, waitingItems, "Approve", rows[0].ID, nothing)
	expectPart(t, tell(room, model, ana, listRoadmap, nothing), "1. Games: no backers yet (chess)")
}
