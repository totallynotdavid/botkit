package community_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/speech"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	// noise is audio the transcription server fails on.
	noise = "noise"
	model = "whisper-1"

	stopped = "I stopped writing down this call"
	// waiting is how long a test waits for a line of a call.
	waiting = 5 * time.Second
)

// openCall is open in a server whose members are in a call where the test says
// what happens. Its transcription server writes the audio back.
func openCall(t *testing.T) (plaza *room, events chan messaging.CallEvent) {
	t.Helper()

	service := httptest.NewServer(http.HandlerFunc(func(reply http.ResponseWriter, request *http.Request) {
		file, _, err := request.FormFile("file")
		if err != nil {
			t.Errorf("the server got no file: %v", err)

			return
		}

		audio, err := io.ReadAll(file)
		if err != nil {
			t.Errorf("read the file: %v", err)
		}

		if string(audio) == noise {
			reply.WriteHeader(http.StatusInternalServerError)
		}

		err = json.NewEncoder(reply).Encode(map[string]string{"text": string(audio)})
		if err != nil {
			t.Errorf("answer: %v", err)
		}
	}))
	t.Cleanup(service.Close)

	server := fake.NewServer()
	events = make(chan messaging.CallEvent, 10)
	server.Call(events)

	return run(t, server, server, nil, speech.New(config.Speech{URL: service.URL, Model: model})), events
}

func person(user messaging.Address) messaging.Entity {
	return messaging.Entity{Address: user, Name: string(user), Mention: "@" + string(user)}
}

func joins(users ...messaging.Address) messaging.CallJoined {
	joined := messaging.CallJoined{Call: messaging.Entity{Address: fake.Lounge, Name: "Lounge"}}
	for _, user := range users {
		joined.People = append(joined.People, person(user))
	}

	return joined
}

func speaks(user messaging.Address, words string) messaging.CallSpoken {
	return messaging.CallSpoken{Speaker: person(user), Audio: []byte(words), MIME: "audio/ogg"}
}

// written waits until line is in the chat of the call and returns that chat.
func (r *room) written(t *testing.T, line string) []string {
	t.Helper()

	for deadline := time.Now().Add(waiting); ; time.Sleep(time.Millisecond) {
		var chat []string

		for _, sent := range r.Sent() {
			if sent.To == fake.Lounge {
				chat = append(chat, sent.Text)
			}
		}

		if slices.ContainsFunc(chat, func(text string) bool { return strings.Contains(text, line) }) {
			return chat
		}

		if time.Now().After(deadline) {
			t.Fatalf("the chat of the call has %q, want %q in it", chat, line)
		}
	}
}

func TestACallIsWrittenDownInItsOwnChat(t *testing.T) {
	t.Parallel()

	chat, events := openCall(t)

	events <- joins(fake.Ana, fake.Luis)

	got := chat.says(t, fake.Ana, "!listen")
	if got.reaction != done {
		t.Fatalf("listen got %+v, want %s", got, done)
	}

	events <- speaks(fake.Ana, "shall we ship it?")

	events <- speaks(fake.Luis, noise)

	events <- speaks(fake.Luis, "")

	events <- joins(fake.Owner)

	events <- speaks(fake.Owner, "yes")

	close(events)

	lines := chat.written(t, stopped)
	if len(lines) != 6 {
		t.Fatalf("the chat of the call has %q, want 6 lines", lines)
	}

	for _, want := range []string{"@ana @luis: I'm in this call", "!hangup"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("the first line is %q, want %q in it", lines[0], want)
		}
	}

	// The notice to the newcomer does not wait for the transcription server.
	said := slices.DeleteFunc(slices.Clone(lines), func(line string) bool { return !strings.HasPrefix(line, "**") })
	want := []string{"**ana**: shall we ship it?", "**luis**: (I could not make this out)", "**owner**: yes"}

	if !slices.Equal(said, want) {
		t.Errorf("wrote %q, want %q", said, want)
	}

	if !slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, "@owner: I'm in this call") }) {
		t.Errorf("the chat of the call has %q, want the newcomer told", lines)
	}
}

func TestWhoMayStopTheWriting(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		in       []messaging.Address
		by       messaging.Address
		reaction string
	}{
		"someone in the call":         {[]messaging.Address{fake.Ana, fake.Luis}, fake.Luis, done},
		"a manager who is not in it":  {[]messaging.Address{fake.Ana}, fake.Owner, done},
		"a member who is not in it":   {[]messaging.Address{fake.Ana}, fake.Luis, refused},
		"the one who asked to listen": {[]messaging.Address{fake.Ana}, fake.Ana, done},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat, events := openCall(t)

			events <- joins(test.in...)

			chat.says(t, fake.Ana, "!listen")

			if got := chat.says(t, test.by, "!hangup"); got.reaction != test.reaction {
				t.Fatalf("hangup got %+v, want %s", got, test.reaction)
			}

			if test.reaction == done {
				chat.written(t, stopped)

				return
			}

			events <- speaks(fake.Ana, "still here")

			chat.written(t, "still here")
		})
	}
}

func TestTheBotLeavesWhenItsTranscriptionServerFails(t *testing.T) {
	t.Parallel()

	chat, events := openCall(t)

	events <- joins(fake.Ana)

	chat.says(t, fake.Ana, "!listen")

	for range 3 {
		events <- speaks(fake.Ana, noise)
	}

	chat.written(t, stopped+": my transcription server does not answer")

	if got := chat.says(t, fake.Ana, "!hangup"); got.reaction != failed {
		t.Errorf("hangup got %+v, want to be told there is no call", got)
	}
}

func TestListenIsRefused(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		prepare func(t *testing.T, chat *room, events chan messaging.CallEvent)
		want    string
	}{
		"outside a call": {
			func(_ *testing.T, chat *room, _ chan messaging.CallEvent) { chat.Call(nil) }, "Join a call first",
		},
		"when the call ends at once": {
			func(_ *testing.T, _ *room, events chan messaging.CallEvent) { close(events) }, "ended before",
		},
		"while it listens to another": {
			func(t *testing.T, chat *room, events chan messaging.CallEvent) {
				t.Helper()

				events <- joins(fake.Luis)

				chat.says(t, fake.Luis, "!listen")
			}, "already in a call",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat, events := openCall(t)
			test.prepare(t, chat, events)

			got := chat.says(t, fake.Ana, "!listen")
			if got.reaction != failed || len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, test.want) {
				t.Errorf("listen got %+v, want %q", got, test.want)
			}
		})
	}
}
