package yunta_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/internal/yunta"
	"github.com/risinghq/botkit/messaging"
)

const (
	soundFeature = "sticker sound"

	redSquare = "color=red:size=64x64:duration=1"
	beep      = "sine=frequency=520:duration=1"

	sendFirst = `{"id": "s1"}`
	speakHi   = `{"id": "s1", "say": "hi all"}`
)

// file has ffmpeg make a file with the ending of name.
func file(t *testing.T, name string, args ...string) []byte {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)

	// #nosec G204 -- the arguments are those of the tests.
	said, err := exec.CommandContext(t.Context(), "ffmpeg", append(args, path)...).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, said)
	}

	// #nosec G304 -- the path is in the directory of the test.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func still(t *testing.T, name string) []byte {
	t.Helper()

	return file(t, name, "-f", "lavfi", "-i", redSquare, "-frames:v", "1")
}

func recording(t *testing.T) []byte {
	t.Helper()

	return file(t, "beep.ogg", "-f", "lavfi", "-i", beep, "-c:a", "libopus")
}

// serve answers every request with data.
func serve(t *testing.T, data []byte) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, err := writer.Write(data)
		if err != nil {
			t.Errorf("serve a file: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	return server.URL
}

// sticker has the bot use tool once, and returns the sticker that it sent.
func sticker(t *testing.T, room *botkittest.Room, model *aitest.Model, tool, input string) *messaging.Sticker {
	t.Helper()

	model.Next(calls(tool, input), aitest.Nothing())

	got := room.Write(ana, tag+" please")
	if len(got.Messages) != 1 || got.Messages[0].Sticker == nil {
		t.Fatalf("%s sent %+v after hearing %q, want one sticker", tool, got.Messages, model.Heard().Last())
	}

	return got.Messages[0].Sticker
}

func TestAStickerSomeoneSentIsNamedAndSentAgain(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	seen := still(t, "seen.webp")

	for range 2 {
		if got := room.WriteSticker(ana, messaging.Sticker{Data: seen}); len(got.Messages) != 0 {
			t.Errorf("the bot answered a sticker with %+v", got.Messages)
		}
	}

	expectPart(t, situation(room, model), "- [s1] sticker")

	model.Next(aitest.Says("Happy cat\nA cat that jumps for joy."))
	room.Advance(time.Minute)

	known := situation(room.In(elsewhere), model)
	expectPart(t, known, "- [s1] Happy cat: A cat that jumps for joy.")
	expectNoPart(t, known, "[s2]")

	if sent := sticker(t, room.In(elsewhere), model, "send_sticker", sendFirst); !bytes.Equal(sent.Data, seen) {
		t.Error("the bot sent another sticker than the one it keeps")
	}

	expectPart(t, tell(room, model, ana, "send_sticker", `{"id": "s9"}`), "There is no sticker s9.")
	expectPart(t, tell(room, model, ana, "name_sticker", `{"id": "1", "name": "Party"}`), `Renamed s1 to "Party".`)
	expectPart(t, situation(room, model), "[s1] Party: A cat")
}

func TestAStickerThatDoesNotOpenIsLookedAtLater(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	room.WriteSticker(ana, messaging.Sticker{Data: still(t, "seen.webp")})

	model.Next(aitest.Fails())
	room.Advance(time.Minute)
	room.Advance(time.Minute)

	model.Next(aitest.Says("Red\nA red square."))
	room.Advance(time.Hour)

	expectPart(t, situation(room, model), "[s1] Red: A red square.")
}

func TestTheOperatorManagesTheStickers(t *testing.T) {
	t.Parallel()

	const (
		feature = "sticker collecting"
		title   = "Stickers"
	)

	room, _ := newGroup(t)
	room.WriteSticker(ana, messaging.Sticker{Data: still(t, "seen.webp")})
	room.Press(feature, title, "Rename", "s1", `{"name": "Red"}`)

	if rows := room.Page(feature, title).Rows; len(rows) != 1 || rows[0].ID != "s1" || rows[0].Cells[0] != "Red" {
		t.Errorf("the page shows %v", rows)
	}

	room.Press(feature, title, "Delete", "s1", `{}`)

	if rows := room.Page(feature, title).Rows; len(rows) != 0 {
		t.Errorf("after it was deleted the page shows %v", rows)
	}
}

func TestTheLibraryIsAlwaysOffered(t *testing.T) {
	t.Parallel()

	const fromLibrary = "- [s1] Red alert: A red square. Something is wrong."

	var (
		folder  = t.TempDir()
		picture = still(t, "red.webp")
		index   = []byte(`[{"picture": "red.webp", "name": "Red alert", "about": "A red square. Something is wrong."}]`)
	)

	for name, data := range map[string][]byte{"red.webp": picture, "stickers.json": index} {
		err := os.WriteFile(filepath.Join(folder, name), data, 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	room, model := newGroup(t, unlimited(), botkittest.Setting("YUNTA_STICKERS", folder))

	// The model would fail the test if it were asked to look at the sticker.
	room.Advance(time.Minute)

	// Someone sends the same one, which is no news.
	room.WriteSticker(ana, messaging.Sticker{Data: picture})
	expectPart(t, situation(room, model), "Nobody has sent a sticker yet.")
	expectPart(t, model.Heard().Rules, fromLibrary)

	if sent := sticker(t, room, model, "send_sticker", sendFirst); !bytes.Equal(sent.Data, picture) {
		t.Error("the bot sent another sticker than that of the library")
	}

	expectPart(t, tell(room, model, ana, "name_sticker", `{"id": "s1", "name": "Mine"}`), "s1 belongs to the library.")
}

func TestTheSoundOfAStickerStaysWithIt(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	sound := recording(t)
	room.WriteSticker(ana, messaging.Sticker{
		Data: still(t, "seen.webp"), Sound: &messaging.Audio{Data: sound, MIME: "audio/ogg"},
	})

	expectPart(t, situation(room, model), "(plays a sound)")

	if sent := sticker(t, room, model, "send_sticker", sendFirst); sent.Sound == nil || !bytes.Equal(sent.Sound.Data, sound) {
		t.Error("the bot did not send the sound")
	}

	room.Switch(soundFeature, false)
	expectNoPart(t, situation(room, model), "(plays a sound)")

	if sent := sticker(t, room, model, "send_sticker", sendFirst); sent.Sound != nil {
		t.Error("the bot sent the sound while sounds are off")
	}
}

func TestAPictureBecomesAStickerThatIsKept(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	picture := messaging.Image{Data: still(t, "seen.png"), MIME: pngType}

	model.Next(calls("make_sticker", `{"name": "Red"}`), aitest.Nothing())

	got := room.Reply(ana, botkittest.Message{From: luis, Image: &picture}, tag+" sticker")
	if len(got.Messages) != 1 || got.Messages[0].Sticker == nil {
		t.Fatalf("the bot sent %+v, want a sticker", got.Messages)
	}

	expectPart(t, model.Heard().Last(), `Made and sent "Red". It is in the list as s1.`)
	expectPart(t, situation(room, model), "- [s1] Red")
	expectPart(t, tell(room, model, ana, "make_sticker", `{}`), "There is no picture")
}

func TestAStickerFromALinkKeepsTheSoundOfItsVideo(t *testing.T) {
	t.Parallel()

	room, model := openGroup(t, yunta.LocalBot(), unlimited())
	link := `{"address": "` + serve(t, file(t, "clip.mp4", "-f", "lavfi", "-i", redSquare, "-f", "lavfi", "-i", beep, "-shortest"))

	if sent := sticker(t, room, model, "sticker_from_link", link+`"}`); !sent.Animated || sent.Sound == nil {
		t.Errorf("animated: %t, with sound: %t", sent.Animated, sent.Sound != nil)
	}

	if sent := sticker(t, room, model, "sticker_from_link", link+`", "mute": true}`); sent.Sound != nil {
		t.Error("a muted sticker has a sound")
	}

	broken := serve(t, still(t, "seen.png")[:60])
	expectPart(t, tell(room, model, ana, "sticker_from_link", `{"address": "`+broken+`"}`), "Try another one.")
}

func TestALinkToThisMachineIsRefused(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t)
	link := `{"address": "` + serve(t, still(t, "seen.png")) + `"}`

	expectPart(t, tell(room, model, ana, "sticker_from_link", link), "That address is not on the open web.")
}

func TestAStickerGetsASound(t *testing.T) {
	t.Parallel()

	room, model := openGroup(t, yunta.LocalBot(), unlimited(),
		botkittest.Setting("BOTKIT_TTS_URL", serve(t, file(t, "speech.wav", "-f", "lavfi", "-i", beep))))
	room.WriteSticker(ana, messaging.Sticker{Data: still(t, "seen.webp")})

	if sent := sticker(t, room, model, "sound_sticker", speakHi); sent.Sound == nil {
		t.Error("the sticker does not speak")
	}

	expectPart(t, situation(room, model), "- [s2] sticker (plays a sound)\n- [s1] sticker")

	expectPart(t, tell(room, model, ana, "sound_sticker", sendFirst), "Give one of say, sound and recording.")
	expectPart(t, tell(room, model, ana, "sound_sticker", `{"id": "s1", "say": "hi", "recording": true}`), "Give only one")
	expectPart(t, tell(room, model, ana, "check_usage", `{}`), "6 characters spoken")

	link := `{"id": "s1", "sound": "` + serve(t, recording(t)) + `"}`
	if sent := sticker(t, room, model, "sound_sticker", link); sent.Sound == nil {
		t.Error("the sticker does not play the recording")
	}
}

func TestAStickerIsSilentWhileSoundsAreOff(t *testing.T) {
	t.Parallel()

	room, model := openGroup(t, yunta.LocalBot(), unlimited())
	room.Switch(soundFeature, false)

	link := `{"address": "` + serve(t, still(t, "square.png")) + `", "say": "hi"}`
	expectPart(t, tell(room, model, ana, "sticker_from_link", link), "It is silent")
}
