package azumi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/internal/azumi"
	"github.com/risinghq/botkit/messaging"
)

const (
	sendLink = "send_from_link"
	sendNote = "send_voice_note"
)

// posted has the model use tool, and returns what the bot sent before its answer.
func posted(t *testing.T, room *botkittest.Room, model *aitest.Model, tool, input string) botkittest.Message {
	t.Helper()

	model.Next(calls(tool, input))
	model.Next(aitest.Says("Done."))

	got := room.Write(ana, "@bot please").Messages
	if len(got) != 2 {
		t.Fatalf("%s %s: the bot sent %+v, want something and an answer", tool, input, got)
	}

	return got[0]
}

func link(address, as string) string {
	return `{"address": "` + address + `", "as": "` + as + `", "name": "a.pdf", "caption": "Look"}`
}

func TestAVideoLinkPlaysInTheChat(t *testing.T) {
	t.Parallel()

	room, model := openGroup(t, azumi.LocalBot(), unlimited())
	moving := file(t, "red.gif", "-f", "lavfi", "-i", redSquare)

	video := posted(t, room, model, sendLink, link(serve(t, moving), "video")).File
	if video == nil || !video.Plays() || video.Video == nil {
		t.Fatalf("a GIF came as %+v, want a video", video)
	}

	if video.Video.Width != 64 || video.Video.Cover == nil {
		t.Errorf("the video is told as %+v, want its size and cover", video.Video)
	}
}

func TestALinkBecomesWhatTheChatShows(t *testing.T) {
	t.Parallel()

	room, model := openGroup(t, azumi.LocalBot(), unlimited())

	picture := posted(t, room, model, sendLink, link(serve(t, still(t, "red.webp")), "picture")).Image
	if picture == nil || picture.MIME != "image/jpeg" || picture.Caption != "Look" {
		t.Errorf("a picture came as %+v, want a JPEG with its caption", picture)
	}

	sound := posted(t, room, model, sendLink, link(serve(t, recording(t)), "audio")).Audio
	if sound == nil || sound.VoiceNote || sound.Seconds != 1 {
		t.Errorf("a recording came as %+v, want one of a second for the player", sound)
	}

	document := posted(t, room, model, sendLink, link(serve(t, []byte("%PDF-1.4")), "document")).File
	if document == nil || document.Name != "a.pdf" || document.MIME != "application/pdf" {
		t.Errorf("a PDF came as %+v, want a document", document)
	}
}

func TestALinkThatDoesNotFitIsExplained(t *testing.T) {
	t.Parallel()

	room, model := openGroup(t, azumi.LocalBot(), unlimited())
	red, page := serve(t, still(t, "red.png")), serve(t, []byte("<html><title>Red</title>"))

	for input, want := range map[string]string{
		link(red, "audio"):                             "a file of type image/png",
		link(page, "document"):                         "That is a page",
		`{"address": "` + red + `", "as": "document"}`: "A document needs a name",
		// A playlist could name files of this machine.
		link(serve(t, []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\n/etc/hostname\n")), "video"): "not one to send so",
	} {
		expectPart(t, tell(room, model, ana, sendLink, input), want)
	}
}

func TestAVoiceNoteIsSpokenAsAsked(t *testing.T) {
	t.Parallel()

	voice := file(t, "speech.wav", "-f", "lavfi", "-i", beep)
	asked := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}

		asked <- string(body)

		_, err = writer.Write(voice)
		if err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	room, model := newGroup(t, unlimited(), botkittest.Setting("BOTKIT_TTS_URL", server.URL))

	note := posted(t, room, model, sendNote, `{"text": "Hi all", "voice": "nova", "manner": "slowly"}`).Audio
	if note == nil || !note.VoiceNote {
		t.Errorf("the bot sent %+v, want a voice note", note)
	}

	body := <-asked
	for _, part := range []string{`"input":"Hi all"`, `"voice":"nova"`, `"instructions":"slowly"`} {
		expectPart(t, body, part)
	}

	expectPart(t, tell(room, model, ana, sendNote, `{"text": "Hi", "voice": "homer"}`), "There is no such voice.")
	expectPart(t, tell(room, model, ana, sendNote, `{"text": "`+strings.Repeat("a", 4001)+`"}`), "at most 4000")
	expectPart(t, tell(room, model, ana, "check_usage", `{}`), "6 characters spoken")
}

func TestAPollLeavesOutWhatIsThereTwice(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())

	poll := posted(t, room, model, "create_poll", `{"question": "When?", "options": ["Friday", " Friday", "", "Sunday"]}`)
	if want := (messaging.Poll{Question: "When?", Options: []string{"Friday", "Sunday"}}).String(); poll.Text != want {
		t.Errorf("the poll was %q, want %q", poll.Text, want)
	}

	expectPart(t, tell(room, model, ana, "create_poll", `{"question": "When?", "options": ["Friday", "Friday"]}`), "2 to")
}
