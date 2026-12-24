package assistant

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
)

const writtenDown = "(A voice message, written down by a program that can mistake a word:)\n"

// speechServer hears the bytes of a recording as its words, and fails on "noise".
func speechServer(t *testing.T) botkittest.Option {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		file, _, err := req.FormFile("file")
		if err != nil {
			t.Errorf("the server got no recording: %v", err)

			return
		}

		said, err := io.ReadAll(file)
		if err != nil {
			t.Errorf("read the recording: %v", err)
		}

		if string(said) == "noise" {
			http.Error(writer, "no", http.StatusInternalServerError)

			return
		}

		err = json.NewEncoder(writer).Encode(map[string]string{"text": string(said)})
		if err != nil {
			t.Errorf("answer: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	return botkittest.Setting("BOTKIT_TRANSCRIBE_URL", server.URL+"/v1")
}

func voice(said string) messaging.Audio {
	return messaging.Audio{Data: []byte(said), MIME: "audio/ogg; codecs=opus"}
}

func TestAVoiceMessageIsAQuestion(t *testing.T) {
	t.Parallel()

	room := newRoom(t, speechServer(t))

	expect(t, room.SpeakDirect("ana", voice("what is a tide")), "user: "+writtenDown+"what is a tide")

	hers := voice("we meet at 5")
	quoted := botkittest.Message{From: "ana", Audio: &hers}

	expect(t, room.Reply("luis", quoted, botkittest.Tag+" when?"),
		"user: I am replying to this message:\n"+writtenDown+"we meet at 5\n\nwhen?")
}

func TestALongVoiceMessageIsCut(t *testing.T) {
	t.Parallel()

	got := newRoom(t, speechServer(t)).SpeakDirect("ana", voice(strings.Repeat("a", maxSpoken)+"bbb")).Text()

	if strings.Contains(got, "b\n") || !strings.HasSuffix(got, "a\n(The voice message goes on.)") {
		t.Errorf("the model read %d characters, which end in %q", len(got), got[max(0, len(got)-40):])
	}
}

func TestAVoiceMessageThatCannotBeHeard(t *testing.T) {
	t.Parallel()

	room := newRoom(t, speechServer(t))

	expect(t, room.SpeakDirect("ana", voice("")), "I hear nobody speak there.")
	expect(t, room.SpeakDirect("ana", voice("noise")), "I could not hear that voice message. Try again later, or write it.")

	hers := voice("we meet at 5")

	expect(t, newRoom(t).Reply("luis", botkittest.Message{From: "ana", Audio: &hers}, botkittest.Tag+" when?"),
		"user: when?\n\n(There is a file of type audio with this, which you cannot open.)")
}
