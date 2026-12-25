package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/messaging"
)

// batches is the made-up batch API. It says back each transcript as its digest.
type batches struct {
	mu sync.Mutex
	// refuses makes it take no batch, slow leaves each one unfinished, and result
	// takes the place of a digest.
	refuses, slow bool
	result        block

	taken   []string
	deleted int
}

// set changes how the API behaves from now on.
func (b *batches) set(change func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	change()
}

func (b *batches) serve(t *testing.T, mux *http.ServeMux) {
	t.Helper()

	handle := func(pattern string, answer func(req *http.Request) (int, any)) {
		mux.HandleFunc(pattern, func(writer http.ResponseWriter, req *http.Request) {
			b.mu.Lock()
			defer b.mu.Unlock()

			status, body := answer(req)

			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(status)

			err := json.NewEncoder(writer).Encode(body)
			if err != nil {
				t.Errorf("write the answer: %v", err)
			}
		})
	}

	const batch = "/v1/messages/batches/{id}"

	handle("POST /v1/messages/batches", b.take)
	handle("GET "+batch, func(*http.Request) (int, any) {
		if b.slow {
			return http.StatusOK, block{"id": "batch", "processing_status": "in_progress"}
		}

		return http.StatusOK, block{"id": "batch", "processing_status": "ended"}
	})
	handle("GET "+batch+"/results", func(*http.Request) (int, any) { return http.StatusOK, b.result })
	handle("DELETE "+batch, func(*http.Request) (int, any) {
		b.deleted++

		return http.StatusOK, block{"id": "batch", "type": "message_batch_deleted"}
	})
}

func (b *batches) take(req *http.Request) (status int, body any) {
	if b.refuses {
		return http.StatusBadRequest, block{"type": "error", "error": block{"type": "invalid_request_error", "message": "no"}}
	}

	var sent struct {
		Requests []struct {
			CustomID string `json:"custom_id"`
			Params   asked  `json:"params"`
		} `json:"requests"`
	}

	err := json.NewDecoder(req.Body).Decode(&sent)
	if err != nil || len(sent.Requests) != 1 {
		return http.StatusBadRequest, block{"type": "error"}
	}

	told := sent.Requests[0].Params.Messages[0].Content[0].Text
	b.taken = append(b.taken, told)

	// What a test chose is for the first batch only.
	if b.result == nil || b.result["custom_id"] != nil {
		b.result = succeeded(told)
	}

	b.result["custom_id"] = sent.Requests[0].CustomID

	return http.StatusOK, block{"id": "batch", "processing_status": "in_progress"}
}

func succeeded(digest string) block {
	return block{"result": block{"type": "succeeded", "message": block{
		"type": "message", "role": "assistant", "content": []block{text(digest)}, "stop_reason": "end_turn",
		"usage": block{"input_tokens": 20_000, "output_tokens": 1000},
	}}}
}

// digesting is a room at 10:00 of a Saturday that has a digest.
func digesting(t *testing.T, api *batches) *botkittest.Room {
	t.Helper()

	room := roomWith(t, api, botkittest.StartingAt(saturday))

	expect(t, room.Write("owner", "!digest daily"),
		"I do not know the timezone of this chat. Tag me and say which city you are in, then try again.")
	use(t, room, "set_timezone", `{"zone": "America/Lima"}`)

	if got := room.Write("owner", "!digest daily").Text(); !strings.HasPrefix(got, "I will post a digest here every ") {
		t.Fatalf("the digest was started with %q", got)
	}

	return room
}

// chatter writes count messages, and returns how a digest shows them.
func chatter(room *botkittest.Room, count int) string {
	var shown strings.Builder

	for number := range count {
		room.Write("ana", fmt.Sprintf("message %d", number))
		fmt.Fprintf(&shown, "%s ana: message %d\n", room.Now().In(time.FixedZone("Lima", -5*3600)).Format("15:04"), number)
	}

	return shown.String()
}

func TestADigestTellsWhatWasSaid(t *testing.T) {
	t.Parallel()

	api := &batches{}
	room := digesting(t, api)

	room.Write("ana", "who\nbrings <@1> and @luis? ana@paper.example https://paper.example/@ana")
	room.Reply("luis", botkittest.Message{From: "ana", Text: "who brings it?"}, "me")
	room.WriteImage("ana", messaging.Image{Data: []byte(png), MIME: "image/png"})
	room.Write("ana", "!list")
	room.WriteDirect("ana", "a private question")

	rest := chatter(room, fewest-3)

	expect(t, room.Advance(20*time.Hour+59*time.Minute), "")
	expect(t, room.Advance(2*digestEvery), "📰 # Saturday, 26 December 2026\n"+
		"10:00 ana: who brings someone and luis? ana@paper.example https://paper.example/@ana\n"+
		"10:00 luis: (replying to \"who brings it?\") me\n"+
		"10:00 ana: (image)\n"+strings.TrimSpace(rest))

	// 20,000 and 1,000 tokens at half the price, and $0.0010 for the timezone.
	expect(t, room.Write("owner", "!spent"), "You: $0.00 of $0.10 in the last 24 hours.\n"+
		"This community: $0.0022 of $3.00 in the last 30 days.")

	if api.deleted != 1 {
		t.Errorf("%d batches were deleted, want 1", api.deleted)
	}

	// All of it was told, so the next morning has nothing.
	expect(t, room.Advance(24*time.Hour), "")
}

func TestAFewMessagesWaitForTheNextDigest(t *testing.T) {
	t.Parallel()

	api := &batches{}
	room := digesting(t, api)

	chatter(room, fewest-1)
	expect(t, room.Advance(24*time.Hour), "")
	chatter(room, 1)

	if len(api.taken) != 0 {
		t.Errorf("the model was asked for %q, want nothing for so few", api.taken)
	}

	got := room.Advance(24 * time.Hour).Text()
	if !strings.Contains(got, "# Saturday, 26 December 2026") || !strings.Contains(got, "# Sunday, 27 December 2026") {
		t.Errorf("the digest was %q, want both days", got)
	}
}

func TestADigestIsDueInTheMorningOfItsChat(t *testing.T) {
	t.Parallel()

	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}

	october := func(day, hour int) time.Time { return time.Date(2026, time.October, day, hour, 0, 0, 0, madrid) }

	// The clocks of Madrid change on Sunday the 25th. Monday is the 26th.
	for _, scenario := range []struct {
		now, want time.Time
		days      int
	}{
		{now: october(24, 6), days: 1, want: october(24, digestHour)},
		{now: october(24, digestHour), days: 1, want: october(25, digestHour)},
		{now: october(24, digestHour), days: 7, want: october(26, digestHour)},
		{now: october(26, digestHour), days: 7, want: october(33, digestHour)},
	} {
		if got := digestAfter(scenario.now.UTC(), madrid, scenario.days); !got.Equal(scenario.want) {
			t.Errorf("every %d days after %s it is due at %s, want %s", scenario.days, scenario.now, got, scenario.want)
		}
	}
}

// digestsOf is a chat with enough messages for the daily digest that is due on
// saturday, and what its community spent, without a room, which fails a test when
// a job does.
func digestsOf(t *testing.T, api *batches) (kept digests, spent func() ai.Dollars) {
	t.Helper()

	mux := http.NewServeMux()
	api.serve(t, mux)

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	model, err := ai.New("test-key", server.URL, "claude-haiku-5-5")
	if err != nil {
		t.Fatal(err)
	}

	database := databaseOf(t, digestsSchema+spendingSchema+zonesSchema)
	kept = digests{
		database: database, zones: zones{database: database},
		spending: spending{database: database, person: ai.Cents(1), community: ai.Cents(1)},
		model:    model, log: slog.New(slog.DiscardHandler),
	}

	_, err = database.ExecContext(t.Context(),
		`INSERT INTO assistant_digests (chat, community, days, next_at) VALUES ('general', 'community', 1, ?)`, saturday.Unix())
	if err != nil {
		t.Fatal(err)
	}

	said := messaging.Overheard{Message: messaging.Message{
		Chat: "general", Community: "community", User: "ana", PushName: "ana", Group: true, Text: "hi", Time: saturday,
	}}
	for range fewest {
		err := kept.hear(t.Context(), said)
		if err != nil {
			t.Fatal(err)
		}
	}

	return kept, func() ai.Dollars {
		used, err := kept.spending.used(t.Context(), said.Message)
		if err != nil {
			t.Fatal(err)
		}

		return used.community
	}
}

// expectDigest checks that the messages are told at due, once and not before.
func expectDigest(t *testing.T, kept digests, service *broken, due time.Time) {
	t.Helper()

	for _, now := range []time.Time{due.Add(-time.Minute), due, due.Add(time.Minute)} {
		err := kept.run(t.Context(), service, now)
		if err != nil {
			t.Errorf("the run at %s failed: %v", now, err)
		}
	}

	got := strings.Join(service.sent, "|")
	if strings.Count(got, "📰") != 1 || !strings.HasPrefix(got, "📰 # Saturday, 26 December 2026") {
		t.Errorf("sent %q, want one digest", got)
	}
}

func TestADigestThatFailsIsToldInTheNextOne(t *testing.T) {
	t.Parallel()

	morning := time.Date(2026, time.December, 27, digestHour, 0, 0, 0, time.UTC)

	for name, scenario := range map[string]struct {
		api      *batches
		down     bool
		again    time.Time
		attempts int
		cost     ai.Dollars
	}{
		"the API takes no batch": {api: &batches{refuses: true}, again: saturday.Add(digestRetry), attempts: 1, cost: 1250},
		"the API writes none": {
			api:   &batches{result: block{"result": block{"type": "errored", "error": block{"error": block{"message": "no"}}}}},
			again: morning, attempts: 2, cost: 1250,
		},
		"the service does not post it": {api: &batches{}, down: true, again: morning, attempts: 2, cost: 2500},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			kept, spent := digestsOf(t, scenario.api)
			service := &broken{down: scenario.down}

			err := kept.run(t.Context(), service, saturday)
			err = errors.Join(err, kept.run(t.Context(), service, saturday.Add(time.Minute)))

			if err == nil || len(service.sent) != 0 {
				t.Fatalf("the first digest ended with %v and sent %q", err, service.sent)
			}

			scenario.api.set(func() { scenario.api.refuses = false })

			service.down = false

			expectDigest(t, kept, service, scenario.again)

			if got := len(scenario.api.taken); got != scenario.attempts {
				t.Errorf("the API took %d batches, want %d", got, scenario.attempts)
			}

			if got := spent(); got != scenario.cost {
				t.Errorf("$%s was spent, want $%s", got, scenario.cost)
			}
		})
	}
}

func TestSmallTalkMakesNoDigest(t *testing.T) {
	t.Parallel()

	api := &batches{result: succeeded("**" + nothing + "**")}
	room := digesting(t, api)

	chatter(room, fewest)
	expect(t, room.Advance(48*time.Hour), "")

	if len(api.taken) != 1 {
		t.Errorf("the model was asked %d times, want 1", len(api.taken))
	}
}

func TestADigestThatEndsForgetsTheMessages(t *testing.T) {
	t.Parallel()

	api := &batches{slow: true}
	room := digesting(t, api)

	chatter(room, fewest)
	expect(t, room.Advance(21*time.Hour+5*time.Minute), "")
	expect(t, room.Write("ana", "!digest"), "I post a digest here every day. `!digest off` ends it.")
	expect(t, room.Write("owner", "!digest off"),
		"There is no digest here any more, and I deleted the messages that I kept for it.")
	expect(t, room.Write("ana", "!digest"), "This chat has no digest. `!digest daily` or `!digest weekly` starts one.")

	// The one that the model was writing is paid for and not posted.
	api.set(func() { api.slow = false })
	expect(t, room.Advance(24*time.Hour), "")

	if len(api.taken) != 1 || api.deleted != 1 {
		t.Errorf("%d batches were taken and %d deleted, want 1 of each", len(api.taken), api.deleted)
	}

	if got := room.Write("ana", "!digest daily").Text(); strings.HasPrefix(got, "I will") {
		t.Errorf("a member started a digest: %q", got)
	}
}

func TestALongChatIsCutAtItsStart(t *testing.T) {
	t.Parallel()

	const long = maxTranscript / maxSaid

	said := transcript{cut: true}
	for number := range long {
		said.lines = append(said.lines, line{id: int64(long - number), person: "1@discord", name: "ana", text: "hi <@1>", at: saturday})
	}

	got := said.tell(time.UTC)
	if !strings.HasPrefix(got, "(Older messages are left out.)\n# Saturday, 26 December 2026\n15:00 ana: hi ana\n") {
		t.Errorf("a long chat starts with %q", got[:100])
	}
}
