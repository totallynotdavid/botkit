package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/botkittest"
)

// newRoom starts the bot with a made-up model. The model answers with every
// message it was sent, so an answer shows what the model knew. It refuses a
// question about secrets, and fails on one about storms.
func newRoom(t *testing.T) *botkittest.Room {
	t.Helper()

	api := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if got := req.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("the key was sent as %q", got)
		}

		var asked struct {
			Messages []struct {
				Role    string `json:"role"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"messages"`
		}

		err := json.NewDecoder(req.Body).Decode(&asked)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}

		known := make([]string, 0, len(asked.Messages))
		for _, message := range asked.Messages {
			known = append(known, message.Role+": "+message.Content[0].Text)
		}

		content := []map[string]string{{"type": "text", "text": strings.Join(known, " | ")}}
		reason := "end_turn"

		switch last := known[len(known)-1]; {
		case strings.Contains(last, "secret"):
			content, reason = nil, "refusal"
		case strings.Contains(last, "storm"):
			http.Error(writer, `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`, http.StatusBadRequest)

			return
		}

		writer.Header().Set("Content-Type", "application/json")

		err = json.NewEncoder(writer).Encode(map[string]any{
			"type": "message", "role": "assistant", "content": content, "stop_reason": reason,
		})
		if err != nil {
			t.Errorf("write the answer: %v", err)
		}
	}))
	t.Cleanup(api.Close)

	return botkittest.NewServer(t, newBot(),
		botkittest.Setting("ASSISTANT_API_KEY", "test-key"),
		botkittest.Setting("ASSISTANT_API_URL", api.URL))
}

func TestAReplyToAnAnswerContinuesItsThread(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	if got := room.Write("ana", "hello all"); len(got.Messages) != 0 {
		t.Errorf("a message for nobody was answered with %+v", got)
	}

	first := room.Write("ana", botkittest.Tag+" one")
	if first.Text() != "user: one" {
		t.Fatalf("a tag was answered with %q", first.Text())
	}

	const thread = "user: one | assistant: user: one | user: two"

	second := room.Reply("luis", first.Messages[0], "two")
	if second.Text() != thread {
		t.Fatalf("a reply was answered with %q, want %q", second.Text(), thread)
	}

	third := room.Reply("ana", second.Messages[0], "three")
	if want := thread + " | assistant: " + thread + " | user: three"; third.Text() != want {
		t.Errorf("a second reply was answered with %q, want %q", third.Text(), want)
	}

	room.Advance(keep + 2*cleanupEvery)

	if got := room.Reply("ana", first.Messages[0], "four").Text(); strings.Contains(got, "assistant:") {
		t.Errorf("an old thread was continued with %q", got)
	}
}

func TestATagInAReplyAsksAboutThatMessage(t *testing.T) {
	t.Parallel()

	room := newRoom(t)
	question := botkittest.Message{From: "ana", Text: "is it 5?"}

	got := room.Reply("luis", question, botkittest.Tag+" check this").Text()
	if !strings.Contains(got, "is it 5?") || !strings.Contains(got, "check this") {
		t.Errorf("the model was asked %q", got)
	}
}

func TestTheUserLearnsThatThereIsNoAnswer(t *testing.T) {
	t.Parallel()

	const failed = "I could not answer that. Try again later."

	tests := map[string]struct{ text, want string }{
		"nothing asked":     {text: "", want: "Write your question next to my name."},
		"the model refuses": {text: " a secret", want: failed},
		"the service fails": {text: " a storm", want: failed},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := newRoom(t).Write("ana", botkittest.Tag+test.text).Text(); got != test.want {
				t.Errorf("the bot said %q, want %q", got, test.want)
			}
		})
	}
}
