package azumi_test

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/internal/azumi"
)

const (
	leaderboard = "leaderboard"
	voteAt      = "https://vote.example/moss"
	// watched is the form of a group that hears of each change, twice a day.
	watched = `{"chat": "general", "on": true, "when": "*/10 * * * *", "quietFrom": 23, "quietTo": 8, "most": 2, "news": true, "language": "English"`

	mossHead = "**Moss** · #2 of 3 · "
	mossRace = "\n\n**4 more votes** and **first place** is ours (Kite, 12).\n2 votes behind us: Nest."
	mossEnd  = "\nVote here 👇\n" + voteAt
)

// votedGroup is a group at 10:00 whose operator is Moss on a board with two others.
// What votes holds is how many Moss has.
func votedGroup(t *testing.T, bot botkit.Bot) (*botkittest.Room, *aitest.Model, *atomic.Int32) {
	t.Helper()

	var votes atomic.Int32

	votes.Store(9)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body := `<!doctype html><title>Board</title><body style="margin:0">
<main style="height:400px">Moss</main><footer style="height:3000px">More</footer>`

		if request.URL.Path != "/" {
			body = fmt.Sprintf(`{"updatedAt": "2026-03-02T10:00:00Z", "projects": [
{"slug": "kite", "name": "Kite", "votes": 12}, {"slug": "moss", "name": "Moss", "votes": %d},
{"slug": "nest", "name": "Nest", "votes": 7}]}`, votes.Load())
		}

		_, err := writer.Write([]byte(body))
		if err != nil {
			t.Errorf("send the board: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	room, model := openGroup(t, bot, unlimited(),
		botkittest.StartingAt(time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC)),
		botkittest.Setting("AZUMI_BOARD_URL", server.URL),
		botkittest.Setting("AZUMI_BOARD_PROJECT", "moss"),
		botkittest.Setting("AZUMI_BOARD_VOTE_URL", voteAt),
		botkittest.Setting("AZUMI_BOARD_CUT_AFTER", "main"))

	return room, model, &votes
}

func TestAGroupHearsWhenTheStandingChanges(t *testing.T) {
	t.Parallel()

	room, model, votes := votedGroup(t, azumi.Bot())
	expectSaid(t, room.Press(leaderboard, groups, "Add", "", watched+`, "note": "like a coach"}`), "Added.")

	model.Next(aitest.Says("the tent is in the car, relax"))
	room.Write(ana, tag+" where is the tent?")

	model.Next(aitest.Says("“Come on, team!”"))
	expect(t, room.Advance(10*time.Minute), mossHead+"9 votes"+mossRace+"\n\nCome on, team!"+mossEnd)

	// The model knows how the bot talks and how the group wants it, but no figure.
	asked := model.Heard().Last()
	expectPart(t, asked, "the tent is in the car, relax")
	expectPart(t, asked, "like a coach")
	expectNoPart(t, asked, "9")

	expect(t, room.Advance(10*time.Minute), "")

	// A line with a figure is not sent.
	votes.Store(10)
	model.Next(aitest.Says("Only 3 to go!"))
	expect(t, room.Advance(10*time.Minute), mossHead+"10 votes\n\n"+
		"**3 more votes** and **first place** is ours (Kite, 12).\n3 votes behind us: Nest.\n\n"+
		"It gets decided right now."+mossEnd)
	expectPart(t, model.Heard().Last(), "Come on, team!")

	// Two is the most for a day.
	votes.Store(11)
	expect(t, room.Advance(10*time.Minute), "")
	expectSaid(t, fmt.Sprint(room.Page(leaderboard, groups).Rows[0].Cells[1]), "Told 2 times today, which is the most")
}

func TestTheOperatorSendsTheStandingNow(t *testing.T) {
	t.Parallel()

	room, model, _ := votedGroup(t, azumi.Bot())
	room.Press(leaderboard, groups, "Add", "", watched+`, "until": "2026-03-01"}`)
	expect(t, room.Advance(10*time.Minute), "")

	model.Next(aitest.Says("Vamos!"))
	expectSaid(t, room.Press(leaderboard, groups, "Send now", "general", `{}`), "Sent.")

	cells := room.Page(leaderboard, groups).Rows[0].Cells
	expectSaid(t, fmt.Sprint(cells[1], ", ", cells[3], ", ", cells[5]), "Ended on 2026-03-01, 1 of 2, #2 with 9 votes")
}

func TestTheStandingComesUnderAPictureOfTheBoard(t *testing.T) {
	t.Parallel()
	needChrome(t)

	room, model, _ := votedGroup(t, azumi.LocalBot())
	room.Press(leaderboard, groups, "Add", "", watched+`, "picture": true}`)
	model.Next(aitest.Says("Vamos!"))

	sent := room.Advance(10 * time.Minute).Messages
	if len(sent) != 1 {
		t.Fatalf("the bot sent %+v, want one message", sent)
	}

	// The picture ends a little below the element that the operator chose.
	if got := sizeOf(t, sent[0]); got != image.Pt(2000, 824) {
		t.Errorf("the picture is %v", got)
	}

	expectPart(t, sent[0].Image.Caption, mossHead+"9 votes")
}

func TestTheModelGetsTheStandingWithNothingToCalculate(t *testing.T) {
	t.Parallel()

	room, model, votes := votedGroup(t, azumi.Bot())
	told := tell(room, model, ana, leaderboard, `{}`)
	expectPart(t, told, mossHead+"9 votes"+mossRace+"\n3 votes would tie with Kite.")
	expectPart(t, told, voteAt)

	// Without votes the feed is no board.
	votes.Store(-1)
	room.Advance(time.Minute)
	expectPart(t, tell(room, model, ana, leaderboard, `{}`), "give no standing from memory")
}
