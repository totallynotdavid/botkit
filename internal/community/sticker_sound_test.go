package community_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
)

// soundOf is the sound of the sticker that the bot sent first.
func soundOf(t *testing.T, got answer) *messaging.Audio {
	t.Helper()

	if len(got.replies) == 0 || got.replies[0].Sticker == nil || got.replies[0].Sticker.Sound == nil {
		t.Fatalf("got %+v, want a sticker with a sound first", got)
	}

	sound := got.replies[0].Sticker.Sound
	if info := probeMedia(t, sound.Data); info.AudioCodec != "opus" || sound.MIME != media.OpusMIME {
		t.Errorf("the sound is %s, %+v, want opus", sound.MIME, info)
	}

	return sound
}

func TestAnAIMakesAStickerWithSound(t *testing.T) {
	t.Parallel()

	speech := buildMediaFixture(t, "-f", "lavfi", "-i", "sine=duration=2", "speech.wav")
	song := &messaging.Media{
		Kind: messaging.MediaAudio, MIME: "audio/wav",
		Raw: buildMediaFixture(t, "-f", "lavfi", "-i", "sine=duration=14", "song.wav"),
	}
	clip := &messaging.Media{Kind: messaging.MediaVideo, MIME: "video/mp4", Raw: buildMediaFixture(t,
		"-f", "lavfi", "-i", "testsrc=duration=8:size=64x64:rate=5", "-f", "lavfi", "-i", "sine=duration=8", "clip.mp4")}
	silent := &messaging.Media{Kind: messaging.MediaVideo, MIME: "video/mp4", Raw: buildMediaFixture(t,
		"-f", "lavfi", "-i", "testsrc=duration=1:size=64x64:rate=5", "silent.mp4")}
	chat := openSpeaking(t, http.StatusOK, speech)

	if sound := soundOf(t, chat.replies(t, `use make_sticker {"sound": "video"}`, clip)); sound.Seconds != 6 {
		t.Errorf("the sound of a clip lasts %d seconds, want those that the sticker shows", sound.Seconds)
	}

	if sound := soundOf(t, chat.replies(t, `use make_sticker {"say": "Hola", "language": "es"}`, silent)); sound.Seconds != 2 {
		t.Errorf("a spoken sound lasts %d seconds, want 2", sound.Seconds)
	}

	expectLast(t, chat.replies(t, `use make_sticker {"sound": "video"}`, silent), "That has no sound.")
	expectLast(t, chat.replies(t, `use make_sticker {"sound": "audio"}`, silent), "There is no such sound")

	// A kept picture gets the sound of the audio that someone replies to.
	chat.replies(t, "!stickers keep test", silent)

	if sound := soundOf(t, chat.replies(t, `use make_sticker {"name": "test", "sound": "audio"}`, song)); sound.Seconds != 10 {
		t.Errorf("the sound of a song lasts %d seconds, want the most that a sticker has", sound.Seconds)
	}
}

func TestAKeptStickerKeepsItsSound(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	received := &messaging.Media{
		Kind: messaging.MediaSticker, MIME: "image/webp",
		Raw: buildMediaFixture(t, "-f", "lavfi", "-i", "color=red:size=64x64", "-frames:v", "1", "red.webp"),
		Sound: &messaging.Media{
			Kind: messaging.MediaAudio, MIME: media.OpusMIME,
			Raw: buildMediaFixture(t, "-f", "lavfi", "-i", "sine=duration=3", "-c:a", "libopus", "sound.ogg"),
		},
	}

	chat.replies(t, "!stickers keep beep", received)

	if sound := soundOf(t, chat.says(t, fake.Luis, "!sticker beep")); sound.Seconds != 3 {
		t.Errorf("the sound lasts %d seconds, want 3", sound.Seconds)
	}
}

func TestAnAIDrawsASticker(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	draw := func(svg string) answer {
		input, err := json.Marshal(map[string]string{"svg": svg})
		if err != nil {
			t.Fatal(err)
		}

		return chat.says(t, fake.Ana, "use draw_sticker "+string(input))
	}

	const open = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">`

	got := draw(open + `<circle cx="256" cy="256" r="200" fill="#fc3"/></svg>`)
	expectLast(t, got, "Sent.")

	if len(got.replies) != 2 || got.replies[0].Sticker == nil {
		t.Fatalf("got %+v, want a sticker first", got)
	}

	// The VP8X header of a WebP says at bit 4 whether it is transparent.
	data := got.replies[0].Sticker.Data
	if info := probeMedia(t, data); info.Width != media.CanvasSize || string(data[12:16]) != "VP8X" || data[20]&0x10 == 0 {
		t.Errorf("the drawing is %+v with header % x, want 512 pixels on a transparent background", info, data[:24])
	}

	for svg, want := range map[string]string{
		open + `<g></svg>`: "The drawing does not work: error: failed to parse SVG",
		open + `<image href="/etc/hostname" width="9" height="9"/></svg>`: "absolute paths are not allowed",
		open + `</svg>`: "The drawing shows nothing.",
		open + strings.Repeat("<g/>", 10_001) + `</svg>`: "The drawing is too long.",
	} {
		expectLast(t, draw(svg), want)
	}
}
