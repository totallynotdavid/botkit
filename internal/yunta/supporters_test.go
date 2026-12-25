package yunta_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

	coffeeSecret = "a-secret"

	listSupporters = "list_supporters"
	listRoadmap    = "list_roadmap"
	vote           = "vote_roadmap"
	nothing        = `{}`
)

// support adds a supporter who gave that many coffees and is who in the chats.
func support(room *botkittest.Room, name, who, coffees string) {
	room.Press(supportersPage, supportersList, "Add", "",
		`{"name": "`+name+`", "who": "`+who+`", "via": "Yape", "coffees": `+coffees+`, "note": "paid a month"}`)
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

// pay sends the bot an event of Buy Me a Coffee, and returns the status it answers.
func pay(t *testing.T, room *botkittest.Room, body, secret string) int {
	t.Helper()

	signed := hmac.New(sha256.New, []byte(secret))
	signed.Write([]byte(body))

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/coffee", strings.NewReader(body))
	request.Header.Set("X-Signature-Sha256", hex.EncodeToString(signed.Sum(nil)))

	answer, _ := room.Request(request)

	return answer.Code
}

func TestACoffeeMakesASupporter(t *testing.T) {
	t.Parallel()

	const alex = `"live_mode": true, "created": 1719825600, "data": {"id": 7, "supporter_name": "Alex", "coffee_count": 3}}`

	room, _ := newGroup(t, botkittest.Setting("YUNTA_COFFEE_SECRET", coffeeSecret))

	for _, step := range []struct {
		name, body, secret string
		status, supporters int
	}{
		{"a wrong signature", `{"type": "donation.created", ` + alex, "another", http.StatusUnauthorized, 0},
		{"no event", `{`, coffeeSecret, http.StatusBadRequest, 0},
		{"the test button", `{"type": "donation.created", "live_mode": false, "data": {"id": 1}}`, coffeeSecret, http.StatusOK, 0},
		{"a coffee", `{"type": "donation.created", ` + alex, coffeeSecret, http.StatusOK, 1},
		{"the same again", `{"type": "donation.created", ` + alex, coffeeSecret, http.StatusOK, 1},
		{"a membership", `{"type": "membership.started", ` + alex, coffeeSecret, http.StatusOK, 2},
		{"its end", `{"type": "membership.cancelled", ` + alex, coffeeSecret, http.StatusOK, 2},
		{"the money back", `{"type": "donation.refunded", ` + alex, coffeeSecret, http.StatusOK, 1},
	} {
		status := pay(t, room, step.body, step.secret)
		rows := room.Page(supportersPage, supportersList).Rows

		if status != step.status || len(rows) != step.supporters {
			t.Fatalf("%s: status %d and supporters %v, want %d and %d", step.name, status, rows, step.status, step.supporters)
		}
	}

	if row := room.Page(supportersPage, supportersList).Rows[0]; row.Cells[0] != "Alex" || row.Cells[3] != 3 {
		t.Errorf("the page shows %v", row)
	}
}

func TestTheOperatorReadsTheListOfCoffees(t *testing.T) {
	t.Parallel()

	const (
		button = "Read from Buy Me a Coffee"
		first  = `{"data": [
			{"support_id": 1, "supporter_name": "Alex", "support_coffees": 3, "support_created_on": "2024-07-01 09:20:01"},
			{"support_id": 2, "supporter_name": null, "payer_name": "Rosa", "support_coffees": 1, "support_created_on": "2024-06-01 10:00:00"}
		], "next_page_url": "https://elsewhere.example/?page=2"}`
		second = `{"data": [{"support_id": 3, "support_created_on": "2024-05-01 10:00:00"}], "next_page_url": null}`
	)

	service := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer token" {
			http.Redirect(writer, request, "/login", http.StatusFound)

			return
		}

		_, err := io.WriteString(writer, map[string]string{"1": first, "2": second}[request.URL.Query().Get("page")])
		if err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(service.Close)

	address := botkittest.Setting("YUNTA_COFFEE_API_URL", service.URL)
	room, _ := newGroup(t, address,
		botkittest.Setting("YUNTA_COFFEE_TOKEN", "token"), botkittest.Setting("YUNTA_COFFEE_SECRET", coffeeSecret))

	// Alex is known from the hook, a second earlier.
	pay(t, room, `{"type": "donation.created", "created": 1719825600, "data": {"id": 7, "supporter_name": "Alex"}}`, coffeeSecret)

	for _, want := range []string{"Read 3 supporters, 2 of them new.", "Read 3 supporters, 0 of them new."} {
		if got := room.Press(supportersPage, supportersList, button, "", nothing); got != want {
			t.Errorf("the button said %q, want %q", got, want)
		}
	}

	refused, _ := newGroup(t, address, botkittest.Setting("YUNTA_COFFEE_TOKEN", "old"))
	if got := refused.Press(supportersPage, supportersList, button, "", nothing); got != "Buy Me a Coffee refused with status 302. Check the token." {
		t.Errorf("a refused token was answered with %q", got)
	}
}
