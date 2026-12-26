package azumi_test

import (
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/internal/azumi"
	"github.com/risinghq/botkit/messaging"
)

const (
	tag = botkittest.Tag
	png = "\x89PNG\r\n\x1a\n"
	// pngType is the type of a picture that begins with png.
	pngType = "image/png"

	ana = "ana"
	// said is what someone replies to.
	said = "at 5"
)

// newGroup starts the bot in a group, with a made-up model.
func newGroup(t *testing.T, opts ...botkittest.Option) (*botkittest.Room, *aitest.Model) {
	t.Helper()

	return openGroup(t, azumi.Bot(), opts...)
}

func openGroup(t *testing.T, bot botkit.Bot, opts ...botkittest.Option) (*botkittest.Room, *aitest.Model) {
	t.Helper()

	model := aitest.New(t)

	return botkittest.NewGroup(t, bot, append([]botkittest.Option{
		botkittest.Setting("AZUMI_API_KEY", "test-key"),
		botkittest.Setting("AZUMI_API_URL", model.URL),
		botkittest.Setting("BOTKIT_SITE_PASSWORD", "a-password-of-the-test"),
	}, opts...)...), model
}

// unlimited is for a test that writes a lot as one member.
func unlimited() botkittest.Option { return botkittest.Setting("AZUMI_PER_MINUTE", "1000") }

func expect(t *testing.T, got botkittest.Answer, want string) {
	t.Helper()

	if got.Text() != want {
		t.Errorf("the bot said %q, want %q", got.Text(), want)
	}
}

func TestATagIsReadAndAnsweredToWhoWroteIt(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t)
	model.Next(aitest.Says("It rained.", "https://rain.example/a", "https://sky.example"))

	got := room.Write(ana, tag+" what happened?")
	expect(t, got, "It rained.\n\nhttps://rain.example/a\nhttps://sky.example")

	if !got.Read || got.Notified != ana {
		t.Errorf("the message was read: %t, and the answer notified %q", got.Read, got.Notified)
	}

	if heard := model.Heard().Last(); !strings.Contains(heard, `by "ana"`) || !strings.HasSuffix(heard, "\nwhat happened?") {
		t.Errorf("the model heard %q", heard)
	}
}

func TestOnlyATagGetsAnAnswer(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t)

	for name, got := range map[string]botkittest.Answer{
		"no tag":  room.Write(ana, "hello all"),
		"help":    room.Write(ana, "!help"),
		"private": room.WriteDirect(ana, "hello"),
	} {
		if len(got.Messages) != 0 || got.Read || got.Reaction != "" {
			t.Errorf("%s: the bot did %+v", name, got)
		}
	}

	if asked := model.Asked(); len(asked) != 0 {
		t.Errorf("the model was asked %v", asked)
	}
}

func TestTheOperatorCanOpenPrivateChats(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, botkittest.Setting("AZUMI_DIRECT_CHATS", "true"))
	model.Next(aitest.Says("Hello!"))

	expect(t, room.WriteDirect(ana, "hello"), "Hello!")
}

func TestAPersonOverTheLimitIsToldOnce(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t)
	model.Next(aitest.Says("one"), aitest.Says("two"), aitest.Says("three"))

	expect(t, room.Write(ana, tag+" one"), "one")
	room.Advance(20 * time.Second)

	refused := room.Write(ana, tag+" two")
	expect(t, refused, "That is over your limit of 1 message a minute. Try again in 40 seconds.")

	if refused.Read || refused.Notified != ana {
		t.Errorf("the refusal was %+v", refused)
	}

	expect(t, room.Write(ana, tag+" two"), "")
	expect(t, room.Write("luis", tag+" two"), "two")

	room.Advance(40 * time.Second)
	expect(t, room.Write(ana, tag+" three"), "three")
}

func TestTheOperatorChangesTheLimitOfAPerson(t *testing.T) {
	t.Parallel()

	const (
		feature = "limits"
		people  = "People"
	)

	room, model := newGroup(t)
	model.Next(aitest.Says("one"), aitest.Says("two"), aitest.Says("three"))

	if refusal := room.Press(feature, people, "Set limit", ana, `{"limit":0}`); refusal != "The limit is 1 or more." {
		t.Errorf("a limit of 0 was answered with %q", refusal)
	}

	room.Press(feature, people, "Set limit", ana, `{"limit":2,"note":"helps a lot"}`)

	if rows := room.Page(feature, people).Rows; len(rows) != 1 || rows[0].Cells[1] != 2 || rows[0].Cells[2] != "helps a lot" {
		t.Errorf("the page shows %v", rows)
	}

	expect(t, room.Write(ana, tag+" one"), "one")
	expect(t, room.Write(ana, tag+" two"), "two")
	expect(t, room.Write(ana, tag+" three"), "That is over your limit of 2 messages a minute. Try again in 60 seconds.")

	room.Advance(time.Minute)
	room.Press(feature, people, "Back to default", ana, `{}`)

	expect(t, room.Write(ana, tag+" three"), "three")
	expect(t, room.Write(ana, tag+" four"), "That is over your limit of 1 message a minute. Try again in 60 seconds.")
}

func TestAChatHasOneConversationUntilAReset(t *testing.T) {
	t.Parallel()

	const past = 10

	room, model := newGroup(t, unlimited())

	for range past + 1 {
		model.Next(aitest.Says("yes"))
		room.Write(ana, tag+" and now?")
	}

	room.SkipAhead(30 * 24 * time.Hour)
	model.Next(aitest.Says("yes"))
	room.Write("luis", tag+" still there?")

	if turns := model.Heard().Turns; len(turns) != 2*past+1 {
		t.Errorf("the model heard %d turns, want %d exchanges and the question", len(turns), past)
	}

	if got := room.Write(ana, tag+" /RESET please").Text(); !strings.HasPrefix(got, "Done, I forgot") {
		t.Errorf("a reset was answered with %q", got)
	}

	model.Next(aitest.Says("no"))
	room.Write(ana, tag+" what did I say?")

	if turns := model.Heard().Turns; len(turns) != 1 {
		t.Errorf("after a reset the model heard %v", turns)
	}
}

func TestTheModelSeesWhatAMessageRepliesTo(t *testing.T) {
	t.Parallel()

	cat := messaging.Image{Data: []byte(png + "cat"), MIME: pngType}

	for name, test := range map[string]struct {
		quoted botkittest.Message
		want   string
	}{
		"a text":        {botkittest.Message{From: ana, Text: said}, "\n(replying to: \"at 5\")\nis it true?"},
		"its own":       {botkittest.Message{Text: said}, "\n(replying to your own message: \"at 5\")\nis it true?"},
		"a picture":     {botkittest.Message{From: ana, Image: &cat}, "\n<image/png>\n(replying to a picture)\nis it true?"},
		"a recording":   {botkittest.Message{From: ana, Audio: &messaging.Audio{MIME: "audio/ogg"}}, "which you cannot hear)\nis it true?"},
		"a bad picture": {botkittest.Message{From: ana, Image: &messaging.Image{Data: []byte("?")}}, "(You cannot see the image: it did not open.)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room, model := newGroup(t)
			model.Next(aitest.Says("yes"))
			expect(t, room.Reply("luis", test.quoted, tag+" is it true?"), "yes")

			if heard := model.Heard().Last(); !strings.HasSuffix(heard, test.want) {
				t.Errorf("the model heard %q, want it to end in %q", heard, test.want)
			}
		})
	}
}

func TestAFailedAnswerSaysSo(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	model.Next(aitest.Fails(), aitest.Says("Here again."))

	expect(t, room.Write(ana, tag+" hello"), "I got tangled up with that one. Could you ask me again?")
	expect(t, room.Write(ana, tag+" hello"), "Here again.")

	if turns := model.Heard().Turns; len(turns) != 1 {
		t.Errorf("the failed question is part of the conversation: %v", turns)
	}
}

func TestASwitchedOffFeatureIsGoneFromTheAnswers(t *testing.T) {
	t.Parallel()

	room, model := openGroup(t, azumi.LocalBot())
	model.Next(aitest.Says("one"), aitest.Says("two"), aitest.Says("three"))

	room.Write(ana, tag+" one")

	if heard := model.Heard(); !strings.Contains(heard.Rules, "Searches the web") || len(heard.Tools) == 0 {
		t.Errorf("with the search the model has the tools %v and the rules %q", heard.Tools, heard.Rules)
	}

	for _, feature := range []string{
		"limits", "quoted messages", "web search", "memory", "checklist", "reminders", "reactions", "usage report",
		"sticker collecting", "sticker sending", "sticker making", soundFeature, "sticker names",
		"files", "polls", "layouts", "screenshots", "sheets", "tone", supportersPage, roadmapPage, githubPage,
	} {
		room.Switch(feature, false)
	}

	expect(t, room.Write(ana, tag+" two"), "two")
	expect(t, room.Reply(ana, botkittest.Message{From: "luis", Text: said}, tag+" three"), "three")

	heard := model.Heard()
	if strings.Contains(heard.Last(), said) || strings.Contains(heard.Rules, "Searches the web") || len(heard.Tools) != 0 {
		t.Errorf("without its features the model has %v, heard %q and has the rules %q", heard.Tools, heard.Last(), heard.Rules)
	}
}
