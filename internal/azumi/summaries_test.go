package azumi_test

import (
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/messaging"
)

const (
	summaries = "Summaries"
	// morning is the form of a summary of the group at 9:00, for the other chat.
	morning = `{"source": "general", "target": "announcements", "when": "0 9 * * *", "on": true}`

	readsAlong = "read along in this chat"
	poster     = "A poster for a concert on Friday."
)

// summedGroup is a group at 8:00 with a summary at 9:00.
func summedGroup(t *testing.T) (*botkittest.Room, *aitest.Model) {
	t.Helper()

	start := time.Date(2026, time.March, 2, 8, 0, 0, 0, time.UTC)
	room, model := newGroup(t, botkittest.StartingAt(start), unlimited())
	room.Press("summaries", summaries, "Add", "", morning)

	return room, model
}

// expectSent checks that a run sent want, and nothing else, to the other chat.
func expectSent(t *testing.T, got botkittest.Answer, want string) {
	t.Helper()

	expect(t, got, want)

	for _, message := range got.Messages {
		if message.To != elsewhere {
			t.Errorf("a summary went to %q, want %q", message.To, elsewhere)
		}
	}
}

func TestASummaryCoversWhatTheGroupWroteSinceTheLastOne(t *testing.T) {
	t.Parallel()

	room, model := summedGroup(t)
	room.Write(ana, "the trip is on Friday")
	room.In(elsewhere).Write(luis, "a secret of the other chat")

	model.Next(aitest.Says("**Ana** set the trip for Friday."))
	expectSent(t, room.Advance(time.Hour), "**general, community** · 1 Mar 08:00 → 2 Mar 09:00\n\n**Ana** set the trip for Friday.")

	asked := model.Heard().Last()
	expectPart(t, asked, "2 Mar 08:00 ana: the trip is on Friday")
	expectNoPart(t, asked, "secret")

	room.Write(luis, "I bring the tent")
	model.Next(aitest.Says("Luis brings the tent."))
	expectSent(t, room.SkipAhead(24*time.Hour), "**general, community** · 2 Mar 09:00 → 3 Mar 09:00\n\nLuis brings the tent.")
	expectNoPart(t, model.Heard().Last(), "the trip")

	// The model has no step for this one.
	expectPart(t, room.SkipAhead(24*time.Hour).Text(), "Nobody wrote anything")
}

func TestASummaryShowsThePicturesThatMatter(t *testing.T) {
	t.Parallel()

	room, model := summedGroup(t)

	model.Next(aitest.Says(poster), aitest.Says("A receipt."), aitest.Says("There is a concert.\n\nPictures: 1"))
	room.WriteImage(ana, messaging.Image{Data: []byte(png + "poster"), MIME: pngType, Caption: "who comes?"})
	room.WriteImage(luis, messaging.Image{Data: []byte(png + "receipt"), MIME: pngType})

	sent := room.Advance(time.Hour).Messages
	if len(sent) != 2 || sent[1].Image == nil {
		t.Fatalf("the bot sent %+v, want a summary and a picture", sent)
	}

	expectPart(t, model.Heard().Last(), "ana: who comes? [picture 1: "+poster+"]")
	expectPart(t, sent[0].Text, "\n\nThere is a concert.")
	expectNoPart(t, sent[0].Text, "Pictures")

	if got := string(sent[1].Image.Data); got != png+"poster" {
		t.Errorf("the bot sent the picture %q, want the poster", got)
	}
}

func TestAFailedSummaryIsCoveredByTheNext(t *testing.T) {
	t.Parallel()

	room, model := summedGroup(t)
	room.Write(ana, "the trip is on Friday")

	model.Next(aitest.Fails())
	expect(t, room.Advance(time.Hour), "")

	rows := room.Page("summaries", summaries).Rows
	if problem := rows[0].Cells[6]; problem == "" {
		t.Error("the page does not say why the summary failed")
	}

	model.Next(aitest.Says("A trip on Friday."))
	expectPart(t, room.SkipAhead(24*time.Hour).Text(), "A trip on Friday.")
	expectPart(t, model.Heard().Last(), "the trip is on Friday")
}

func TestASummaryKnowsWhatTheBotAnswered(t *testing.T) {
	t.Parallel()

	room, model := summedGroup(t)

	model.Next(aitest.Says("The bus leaves at seven."))
	room.Write(ana, tag+"when does the bus leave?")

	model.Next(aitest.Says("Ana asked for the bus."))
	room.Advance(time.Hour)

	expectPart(t, model.Heard().Last(), "when does the bus leave?\n2 Mar 08:00 Azumi: The bus leaves at seven.")
}

func TestTheBotReadsAlongOnlyWhereASummaryNeedsIt(t *testing.T) {
	t.Parallel()

	room, model := summedGroup(t)
	expectPart(t, situation(room, model), readsAlong)
	expectNoPart(t, situation(room.In(elsewhere), model), readsAlong)

	room.Switch("summaries", false)
	expectNoPart(t, situation(room, model), readsAlong)

	kept := room.Page("summaries", summaries).Rows[0].Cells[4]
	if kept != 2 {
		t.Errorf("the bot kept %v messages, want the question and the answer from before the switch", kept)
	}

	room.SkipAhead(15 * 24 * time.Hour)

	kept = room.Page("summaries", summaries).Rows[0].Cells[4]
	if kept != 0 {
		t.Errorf("the bot kept %v messages for 15 days, want none", kept)
	}
}

func TestASummaryNeedsATimeThatExists(t *testing.T) {
	t.Parallel()

	room, _ := newGroup(t)
	room.Press("summaries", summaries, "Add", "", `{"source": "general", "target": "general", "when": "0 25 * * *", "on": true}`)

	if rows := room.Page("summaries", summaries).Rows; len(rows) != 0 {
		t.Errorf("the page has %v, want no summary", rows)
	}
}
