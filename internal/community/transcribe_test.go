package community_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/speech"
	"github.com/totallynotdavid/botkit/messaging"
)

const said = "what ana said"

// recording is a voice message a member sent.
func recording() *messaging.Media {
	return &messaging.Media{Kind: messaging.MediaAudio, MIME: "audio/ogg; codecs=opus", Raw: []byte(said)}
}

// openHearing is open with a transcription server that gives answer to the
// recording, and to nothing else.
func openHearing(t *testing.T, status int, answer string) *room {
	t.Helper()

	service := httptest.NewServer(http.HandlerFunc(func(reply http.ResponseWriter, request *http.Request) {
		file, header, err := request.FormFile("file")
		if err != nil {
			t.Errorf("the server got no file: %v", err)

			return
		}

		audio, err := io.ReadAll(file)
		if err != nil {
			t.Errorf("read the file: %v", err)
		}

		got := [...]string{
			request.URL.Path, request.Header.Get("Authorization"), request.FormValue("model"),
			header.Filename, string(audio),
		}
		want := [...]string{"/v1/audio/transcriptions", "Bearer secret", model, "audio.ogg", said}

		if got != want {
			t.Errorf("the server got %q, want %q", got, want)
		}

		reply.WriteHeader(status)

		_, err = io.WriteString(reply, answer)
		if err != nil {
			t.Errorf("answer: %v", err)
		}
	}))
	t.Cleanup(service.Close)

	server := fake.NewServer()

	return run(t, server, server, nil, speech.New(config.Speech{
		URL: service.URL + "/v1/", Key: "secret", Model: model,
	}))
}

// replies has ana write text in reply to a message with media.
func (r *room) replies(t *testing.T, text string, media *messaging.Media) answer {
	t.Helper()

	quoted := &messaging.Quoted{Media: media}

	return r.delivers(t, messaging.Message{
		Chat: fake.General, Sender: fake.Ana, Group: true, Community: fake.Community, Text: text, Quoted: quoted,
	})
}

func TestAVoiceMessageIsWrittenDownOnRequest(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		status   int
		answer   string
		want     string
		reaction string
	}{
		"speech": {
			http.StatusOK, `{"text":" Ask not what your country can do for you,\n ask what you can do.\n"}`,
			"Ask not what your country can do for you, ask what you can do.", done,
		},
		"silence":                   {http.StatusOK, `{"text":" [BLANK_AUDIO]\n"}`, "nobody speak", failed},
		"an error with status 200":  {http.StatusOK, `{"error":"failed to read audio"}`, "", failed},
		"a server that is down":     {http.StatusBadGateway, `down`, "", failed},
		"an answer that is no JSON": {http.StatusOK, `<html>`, "", failed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := openHearing(t, test.status, test.answer).replies(t, "!transcribe", recording())
			if got.reaction != test.reaction {
				t.Errorf("reaction %q, want %q", got.reaction, test.reaction)
			}

			var text strings.Builder
			for _, reply := range got.replies {
				text.WriteString(reply.Text)
			}

			if !strings.Contains(text.String(), test.want) || strings.Contains(text.String(), "BLANK") {
				t.Errorf("replied %q, want %q in it", text.String(), test.want)
			}
		})
	}
}

func TestOnlyAudioIsTranscribed(t *testing.T) {
	t.Parallel()

	chat := openHearing(t, http.StatusOK, `{"text":"never asked for"}`)

	for name, media := range map[string]*messaging.Media{
		"no reply":           nil,
		"a reply to a photo": {Kind: messaging.MediaImage, MIME: "image/png", Raw: []byte("pixels")},
	} {
		got := chat.replies(t, "!transcribe", media)
		if got.reaction != failed || len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, "Reply to a voice message") {
			t.Errorf("%s got %+v, want to be told to reply to a voice message", name, got)
		}
	}

	// A voice message that nobody asks about stays unread.
	if got := chat.replies(t, "listen to this", recording()); len(got.replies) != 0 {
		t.Errorf("chatter about a voice message got %+v, want no answer", got)
	}
}

func TestWithoutAServerThereIsNoTranscribeCommand(t *testing.T) {
	t.Parallel()

	chat := open(t)

	if got := chat.replies(t, "!transcribe", recording()); len(got.replies) != 0 || got.reaction != "" {
		t.Errorf("transcribe got %+v, want no answer", got)
	}

	help := chat.says(t, fake.Ana, "!help")
	if len(help.replies) != 1 || strings.Contains(help.replies[0].Text, "transcribe") {
		t.Errorf("help got %+v, want it without transcribe", help)
	}
}
