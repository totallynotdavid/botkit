package community_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/messaging"
)

func expectLast(t *testing.T, got answer, want string) {
	t.Helper()

	if len(got.replies) == 0 || !strings.Contains(got.replies[len(got.replies)-1].Text, want) {
		t.Errorf("got %+v, want %q at the end", got, want)
	}
}

func TestAnAIRemovesAMemberOnlyOnceItsUserConfirms(t *testing.T) {
	t.Parallel()

	const removes = `use remove_member {"member": "@luis", "reason": "Spam"}`

	chat := open(t)
	stays := func(after string) {
		t.Helper()

		if _, here := chat.Members()[fake.Luis]; !here {
			t.Fatalf("luis was removed after %s", after)
		}
	}

	expectLast(t, chat.says(t, fake.Ana, removes), noPermission)
	expectLast(t, chat.says(t, fake.Owner, removes), "Warn luis before kicking")
	chat.set(t, "!warn @luis Spam")

	expectLast(t, chat.says(t, fake.Owner, removes), "Remove @luis from here?")
	stays("the question")
	chat.says(t, fake.Ana, "yes")
	stays("a yes of somebody else")
	expectLast(t, chat.says(t, fake.Owner, "wait"), "They did not confirm it, so nothing changed.")
	stays("another answer")

	chat.says(t, fake.Owner, removes)
	expectLast(t, chat.says(t, fake.Owner, "Yes"), "Removed.")

	if _, here := chat.Members()[fake.Luis]; here {
		t.Error("luis is still here after the yes")
	}
}

func TestAnAISpeaks(t *testing.T) {
	t.Parallel()

	wav := buildMediaFixture(t, "-f", "lavfi", "-i", "sine=frequency=520:duration=1", "-ac", "1", "-ar", "22050", "tts.wav")
	chat := openSpeaking(t, http.StatusOK, wav)

	got := chat.says(t, fake.Ana, `use send_voice_message {"text": "Good morning", "language": "en"}`)
	expectLast(t, got, "Sent.")

	if len(got.replies) != 2 || got.replies[0].Audio == nil || !got.replies[0].Audio.VoiceNote {
		t.Errorf("got %+v, want a voice message first", got)
	}

	expectLast(t, chat.says(t, fake.Ana, `use send_voice_message {"text": " ", "language": "en"}`), "There is nothing to say.")
	expectLast(t, open(t).says(t, fake.Ana, `use send_voice_message {"text": "Hi"}`), "There is no tool")
}

func TestAnAIMakesASticker(t *testing.T) {
	t.Parallel()

	chat := open(t)
	picture := buildMediaFixture(t, "-f", "lavfi", "-i", "color=red:size=64x64", "-frames:v", "1", "picture.png")

	got := chat.delivers(t, messaging.Message{
		Chat: fake.General, Sender: fake.Ana, PushName: string(fake.Ana), Group: true, Community: fake.Community,
		Text: "use make_sticker {}", Media: &messaging.Media{Kind: messaging.MediaImage, MIME: pngMIME, Raw: picture},
	})
	expectLast(t, got, "Sent.")

	if len(got.replies) != 2 || got.replies[0].Sticker == nil {
		t.Errorf("got %+v, want a sticker first", got)
	}

	expectLast(t, chat.says(t, fake.Ana, "use make_sticker {}"), "There is no image, GIF or short video")
}
