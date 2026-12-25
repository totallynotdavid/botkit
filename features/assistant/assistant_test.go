package assistant

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/polls"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	png    = "\x89PNG\r\n\x1a\n"
	failed = "I could not answer that. Try again later."
)

type asked struct {
	System []struct {
		Text string `json:"text"`
	} `json:"system"`
	Messages []struct {
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			// Content is what a tool said.
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Source struct {
				MediaType string `json:"media_type"`
				Data      string `json:"data"`
			} `json:"source"`
		} `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Name string `json:"name"`
	} `json:"tools"`
}

// shown is what follows the PNG signature in a picture.
func shown(picture string) string {
	data, err := base64.StdEncoding.DecodeString(picture)
	if err != nil {
		return "not base64: " + err.Error()
	}

	return strings.TrimPrefix(string(data), png)
}

// String is the whole conversation in one line. A picture reads as its type and
// what follows the PNG signature.
func (a asked) String() string {
	turns := make([]string, 0, len(a.Messages))

	for _, message := range a.Messages {
		var turn strings.Builder

		turn.WriteString(message.Role + ":")

		for _, block := range message.Content {
			if block.Type == "image" {
				fmt.Fprintf(&turn, " <%s %s>", block.Source.MediaType, shown(block.Source.Data))
			}

			// The time differs in each run of a test.
			if block.Text != "" && !strings.HasPrefix(block.Text, sentAt) {
				turn.WriteString(" " + block.Text)
			}

			for _, result := range block.Content {
				fmt.Fprintf(&turn, " [%s]", result.Text)
			}
		}

		turns = append(turns, turn.String())
	}

	return strings.Join(turns, " | ")
}

// last is the message that the model answers now.
func (a asked) last() string {
	return asked{Messages: a.Messages[len(a.Messages)-1:]}.String()
}

// canSearch reports whether the model may search the web.
func (a asked) canSearch() bool {
	for _, tool := range a.Tools {
		if tool.Name == "web_search" {
			return true
		}
	}

	return false
}

// memories is what the model was told that the chat remembers, one numbered line
// each.
func (a asked) memories() string {
	_, list, _ := strings.Cut(a.System[1].Text, remembered+"\n")

	return list
}

type block map[string]any

func call(tool string, input block) []block {
	return []block{{"type": "tool_use", "id": "toolu_1", "name": tool, "input": input}}
}

func text(text string, citations ...block) block {
	return block{"type": "text", "text": text, "citations": citations}
}

func cite(url string) block {
	return block{
		"type": "web_search_result_location", "title": "A page", "url": url, "cited_text": "", "encrypted_index": "x",
	}
}

// toolFor calls the tool that the last message asks for, if any.
func toolFor(question asked) []block {
	known := question.last()

	if fact, ok := strings.CutPrefix(known, "user: remember "); ok {
		return call("remember", block{"text": fact})
	}

	if use, ok := strings.CutPrefix(known, "user: use "); ok {
		name, input, _ := strings.Cut(use, " ")

		return []block{{"type": "tool_use", "id": "toolu_1", "name": name, "input": json.RawMessage(input)}}
	}

	if number, ok := strings.CutPrefix(known, "user: forget "); ok {
		return call("forget", block{"id": json.Number(number)})
	}

	return nil
}

// told is what the model was told besides the conversation, if the last message
// asks for that.
func told(question asked) string {
	if strings.Contains(question.last(), "write only "+nothing) {
		return joinIn(question)
	}

	switch question.last() {
	case "user: recall":
		return "I know:\n" + question.memories()
	case "user: who?":
		var stamps []string

		for _, message := range question.Messages {
			if message.Role == "user" {
				_, name, _ := strings.Cut(message.Content[0].Text, " by ")
				stamps = append(stamps, name)
			}
		}

		return strings.Join(stamps, " ")
	case "user: tell":
		return question.Messages[len(question.Messages)-1].Content[0].Text + "\n" + question.System[1].Text
	default:
		return ""
	}
}

// search looks for news, or says what the model was told when it cannot.
func search(question asked) (content []block, stop string) {
	if !question.canSearch() {
		return []block{text(question.System[1].Text)}, "end_turn"
	}

	return []block{
		text("I will search."),
		{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search", "input": block{"query": "news"}},
	}, "pause_turn"
}

// answerOf is what the made-up model does: it says back the whole conversation,
// so an answer shows what the model knew. Some words make it do something else.
func answerOf(question asked) (content []block, stop string, outputTokens int) {
	const cheap = 1000

	known := question.String()
	last := question.last()

	if used := toolFor(question); used != nil {
		return used, "tool_use", cheap
	}

	if said := told(question); said != "" {
		return []block{text(said)}, "end_turn", cheap
	}

	switch {
	case last == "user: [Reacted.]", last == "user: mumble", strings.Contains(known, "say nothing"):
		return nil, "end_turn", cheap
	case strings.Contains(last, "secret"):
		return nil, "refusal", cheap
	case strings.Contains(last, "costly"):
		return []block{text("done")}, "end_turn", 200 * cheap
	case last == "user: news":
		content, stop = search(question)

		return content, stop, cheap
	case strings.Contains(last, "I will search."):
		paper := cite("https://www.paper.example/a_(b)")

		return []block{
			{"type": "web_search_tool_result", "tool_use_id": "srvtoolu_1", "content": []block{}},
			text("It rained"),
			text(" a lot", paper, cite("https://rain.example")),
			text(" today.", cite("https://paper.example/other"), cite("https://sky.example"), cite("https://sun.example")),
		}, "end_turn", cheap
	default:
		return []block{text(known)}, "end_turn", cheap
	}
}

// newRoom starts the bot with a made-up model. It fails on a question about
// storms, and never finishes one that is slow.
func newRoom(t *testing.T, opts ...botkittest.Option) *botkittest.Room {
	t.Helper()

	return roomWith(t, &batches{}, opts...)
}

func roomWith(t *testing.T, digests *batches, opts ...botkittest.Option) *botkittest.Room {
	t.Helper()

	mux := http.NewServeMux()
	digests.serve(t, mux)

	mux.HandleFunc("POST /v1/messages", func(writer http.ResponseWriter, req *http.Request) {
		var question asked

		err := json.NewDecoder(req.Body).Decode(&question)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}

		known := question.String()

		if strings.Contains(known, "storm") {
			http.Error(writer, `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`, http.StatusBadRequest)

			return
		}

		if strings.Contains(known, "slow") {
			<-req.Context().Done()

			return
		}

		content, stop, outputTokens := answerOf(question)

		writer.Header().Set("Content-Type", "application/json")

		err = json.NewEncoder(writer).Encode(block{
			"type": "message", "role": "assistant", "content": content, "stop_reason": stop,
			"usage": block{"input_tokens": 0, "output_tokens": outputTokens},
		})
		if err != nil {
			t.Errorf("write the answer: %v", err)
		}
	})

	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)

	return botkittest.NewServer(t, botkit.Bot{
		Name: "assistant", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{New, polls.New, newTides},
	}, append(opts,
		botkittest.Setting("ASSISTANT_API_KEY", "test-key"),
		botkittest.Setting("ASSISTANT_API_URL", api.URL))...)
}

func pictureOf(what, caption string) messaging.Image {
	return messaging.Image{Data: []byte(png + what), MIME: "image/jpeg", Caption: caption}
}

func expect(t *testing.T, got botkittest.Answer, want string) {
	t.Helper()

	if got.Text() != want {
		t.Errorf("the bot said %q, want %q", got.Text(), want)
	}
}

func TestAReplyToAnAnswerContinuesItsThread(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	expect(t, room.Write("ana", "hello all"), "")

	first := room.WriteImage("ana", pictureOf("cat", botkittest.Tag+" one"))
	expect(t, first, "user: <image/png cat> one")

	const thread = "user: <image/png cat> one | assistant: user: <image/png cat> one | user: two"

	second := room.Reply("luis", first.Messages[0], "two")
	expect(t, second, thread)
	expect(t, room.Reply("ana", second.Messages[0], "three"), thread+" | assistant: "+thread+" | user: three")

	room.SkipAhead(keep + 2*cleanupEvery)

	if got := room.Reply("ana", first.Messages[0], "four").Text(); strings.Contains(got, "assistant:") {
		t.Errorf("an old thread was continued with %q", got)
	}
}

func TestALongThreadShowsOnlyItsNewestPictures(t *testing.T) {
	t.Parallel()

	names := []string{"a", "b", "c", "d"}
	past := make([]exchange, 0, len(names))

	for _, name := range names {
		past = append(past, exchange{question: question{picture: picture{mime: "image/png", data: []byte(name)}}, answer: name})
	}

	sent, err := json.Marshal(block{"messages": conversation(past, past[0].question, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}

	var got asked

	err = json.Unmarshal(sent, &got)
	if err != nil {
		t.Fatal(err)
	}

	const want = "user: (There was a picture here.) | assistant: a | user: <image/png b> | assistant: b | " +
		"user: <image/png c> | assistant: c | user: <image/png d> | assistant: d | user: <image/png a>"
	if got.String() != want {
		t.Errorf("the model was sent %q, want %q", got, want)
	}
}

func TestATagInAReplyAsksAboutThatMessage(t *testing.T) {
	t.Parallel()

	room := newRoom(t)
	cat := pictureOf("cat", "")
	question := botkittest.Message{From: "ana", Text: "is it 5?", Image: &cat}

	expect(t, room.Reply("luis", question, botkittest.Tag+" check this"),
		"user: <image/png cat> I am replying to this message:\nis it 5?\n\ncheck this")
	expect(t, room.Reply("luis", botkittest.Message{From: "ana", Image: &cat}, botkittest.Tag), "user: <image/png cat>")
}

func TestAnAnswerFromTheWebNamesItsSources(t *testing.T) {
	t.Parallel()

	expect(t, newRoom(t).Write("ana", botkittest.Tag+" news"), "It rained a lot today.\n\n🔗 "+
		"[paper.example](https://www.paper.example/a_%28b%29), [rain.example](https://rain.example), "+
		"[sky.example](https://sky.example)")
}

func TestTheBotRemembersUntilItIsAskedToForget(t *testing.T) {
	t.Parallel()

	const (
		recall  = botkittest.Tag + " recall"
		nothing = "I remember nothing in this chat. Tag me and ask me to remember something."
	)

	room := newRoom(t)
	expect(t, room.Write("ana", "!memories"), nothing)

	expect(t, room.Write("ana", botkittest.Tag+" remember Ana likes\ntea"),
		"user: remember Ana likes\ntea | assistant: | user: [Saved.]")
	room.Write("luis", botkittest.Tag+" remember we meet on Friday")
	room.SkipAhead(keep + 2*cleanupEvery)

	expect(t, room.Write("luis", recall), "I know:\n1. Ana likes tea\n2. we meet on Friday")
	expect(t, room.Write("luis", "!memories"), "- Ana likes tea\n- we meet on Friday")
	expect(t, room.WriteDirect("ana", "!memories"), nothing)

	expect(t, room.WriteDirect("ana", "forget 1"), "user: forget 1 | assistant: | user: [There is no memory 1.]")
	expect(t, room.Write("luis", botkittest.Tag+" forget 1"), "user: recall | assistant: I know:\n1. Ana likes tea\n"+
		"2. we meet on Friday | user: forget 1 | assistant: | user: [Forgotten.]")
	expect(t, room.Write("ana", recall), "I know:\n2. we meet on Friday")
}

func TestMemoriesHaveALimit(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.Setting("ASSISTANT_PERSON_CENTS_PER_DAY", "1000"))

	long := botkittest.Tag + " remember " + strings.Repeat("ñ", maxMemory)
	if got := room.Write("ana", long+"ñ").Text(); !strings.HasSuffix(got, "[That is too long. A memory has up to 300 characters.]") {
		t.Errorf("a long memory was answered with %q", got)
	}

	for range maxMemories {
		if got := room.Write("ana", long).Text(); !strings.HasSuffix(got, "[Saved.]") {
			t.Fatalf("a memory was answered with %q", got)
		}

		room.Advance(pause)
	}

	const full = "[This chat has 50 memories, which is the most. One has to be forgotten first.]"
	if got := room.Write("ana", long).Text(); !strings.HasSuffix(got, full) {
		t.Errorf("one memory too many was answered with %q", got)
	}
}

func TestAResetEndsTheThreadsAndKeepsTheMemories(t *testing.T) {
	t.Parallel()

	room := newRoom(t)
	room.Write("ana", botkittest.Tag+" remember tea")
	room.Advance(pause)

	first := room.Write("ana", botkittest.Tag+" one")

	if got := room.Write("ana", "!reset").Text(); strings.HasPrefix(got, "I forgot") {
		t.Errorf("a member reset the group: %q", got)
	}

	if got := room.Reply("ana", first.Messages[0], "two").Text(); !strings.Contains(got, "assistant:") {
		t.Errorf("the thread ended without a reset: %q", got)
	}

	expect(t, room.Write("owner", "!reset"), "I forgot the conversations of this chat. I still have its memories, reminders and list.")

	if got := room.Reply("ana", first.Messages[0], "two").Text(); strings.Contains(got, "assistant:") {
		t.Errorf("the thread went on after a reset: %q", got)
	}

	expect(t, room.Write("ana", "!memories"), "- tea")
}

func TestTheUserHearsBackWithoutAnAnswer(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		text    string
		picture []byte
		want    string
	}{
		"nothing asked":        {want: "Write your question next to my name."},
		"the model refuses":    {text: " a secret", want: failed},
		"the service fails":    {text: " a storm", want: failed},
		"always empty":         {text: " say nothing", want: failed},
		"empty at first":       {text: " mumble", want: "user: mumble | user: " + askAgain},
		"an unknown picture":   {picture: []byte("cat"), want: "I cannot open that picture. Send it as JPEG, PNG, GIF or WebP."},
		"a picture is too big": {picture: make([]byte, maxPicture+1), want: "That picture is too big. I can look at one of up to 5 MB."},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room := newRoom(t)

			if test.picture != nil {
				expect(t, room.WriteImage("ana", messaging.Image{Data: test.picture, Caption: botkittest.Tag}), test.want)

				return
			}

			expect(t, room.Write("ana", botkittest.Tag+test.text), test.want)
		})
	}
}

func TestNobodySpendsPastTheLimits(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.Setting("ASSISTANT_COMMUNITY_CENTS_PER_MONTH", "20"))

	const (
		costly    = botkittest.Tag + " costly"
		personal  = "You have used your $0.10 of the last 24 hours. Ask me again later."
		community = "This community has used its $0.20 of the last 30 days."
	)

	expect(t, room.Write("ana", costly), "done")
	expect(t, room.Write("ana", costly), personal)
	expect(t, room.Write("ana", "!spent"),
		"You: $0.10 of $0.10 in the last 24 hours.\nThis community: $0.10 of $0.20 in the last 30 days.")

	room.SkipAhead(personWindow + time.Minute)

	expect(t, room.Write("ana", costly), "done")
	expect(t, room.Write("luis", costly), community)
	expect(t, room.WriteDirect("luis", "costly"), "done")

	room.SkipAhead(communityWindow + time.Minute)

	expect(t, room.Write("luis", costly), "done")
}

func TestTheBotStopsSearchingAtHalfOfALimit(t *testing.T) {
	t.Parallel()

	const news = botkittest.Tag + " news"

	for limit, writer := range map[string]string{
		"ASSISTANT_PERSON_CENTS_PER_DAY":      "ana",
		"ASSISTANT_COMMUNITY_CENTS_PER_MONTH": "luis",
	} {
		t.Run(limit, func(t *testing.T) {
			t.Parallel()

			room := newRoom(t, botkittest.Setting("ASSISTANT_PERSON_CENTS_PER_DAY", "1000"), botkittest.Setting(limit, "20"))

			if got := room.Write(writer, news).Text(); !strings.HasPrefix(got, "It rained") {
				t.Errorf("below half, the bot said %q", got)
			}

			expect(t, room.Write("ana", botkittest.Tag+" costly"), "done")
			room.Advance(pause)

			if got := room.Write(writer, news).Text(); !strings.HasSuffix(got, noSearch) {
				t.Errorf("above half, the bot said %q", got)
			}
		})
	}
}

func TestACostCountsEachKindOfToken(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		model string
		took  anthropic.Usage
		want  dollars
	}{
		"each kind": {
			model: "claude-haiku-5-5",
			took: anthropic.Usage{
				InputTokens: 10_000, CacheCreationInputTokens: 10_000, CacheReadInputTokens: 10_000, OutputTokens: 1000,
				ServerToolUse: anthropic.ServerToolUsage{WebSearchRequests: 2},
			},
			want: 1000 + 1250 + 100 + 500 + 2*searchPrice,
		},
		"a part of a millionth": {model: "claude-haiku-5-5", took: anthropic.Usage{InputTokens: 1}, want: 1},
		"a long prompt": {
			model: "claude-haiku-5-5", took: anthropic.Usage{InputTokens: 1000, CacheReadInputTokens: longPrompt}, want: 5500,
		},
		"a long prompt at one price": {
			model: "claude-opus-5-6", took: anthropic.Usage{InputTokens: 2 * longPrompt}, want: 800_000,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rates, err := priceOf(test.model)
			if err != nil {
				t.Fatal(err)
			}

			var total usage

			total.add(test.took, rates)

			if total.cost != test.want {
				t.Errorf("it cost %d, want %d", total.cost, test.want)
			}
		})
	}
}

func TestAFailureCountsWhatItMayHaveCost(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.Setting("ASSISTANT_TIMEOUT", "1s"))

	const spent = "You: $%s of $0.10 in the last 24 hours.\nThis community: $%s of $3.00 in the last 30 days."

	expect(t, room.Write("ana", botkittest.Tag+" a storm"), failed)
	expect(t, room.Write("ana", "!spent"), fmt.Sprintf(spent, "0.00", "0.00"))

	expect(t, room.Write("ana", botkittest.Tag+" slow"), failed)
	expect(t, room.Write("ana", "!spent"), fmt.Sprintf(spent, "0.0253", "0.0253"))
}
