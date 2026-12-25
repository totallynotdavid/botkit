package ai_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/sqlite"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

type object map[string]any

// request is what a test reads of one to the API.
type request struct {
	Messages []struct {
		Content []struct {
			Type   string `json:"type"`
			Text   string `json:"text"`
			Source struct {
				Data []byte `json:"data"`
			} `json:"source"`
		} `json:"content"`
	} `json:"messages"`
}

// modelThat asks a made-up API, which answers each request with a message.
func modelThat(t *testing.T, name string, answer func(request) object) ai.Model {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		var sent request

		err := json.NewDecoder(req.Body).Decode(&sent)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}

		writer.Header().Set("Content-Type", "application/json")

		err = json.NewEncoder(writer).Encode(answer(sent))
		if err != nil {
			t.Errorf("write the answer: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	model, err := ai.New("test-key", server.URL, name)
	if err != nil {
		t.Fatal(err)
	}

	return model
}

func says(text string, usage object) object {
	return object{
		"type": "message", "role": "assistant", "stop_reason": "end_turn", "usage": usage,
		"content": []object{{"type": "text", "text": text}},
	}
}

// toolboxWith is that of a bot with one tool.
func toolboxWith(t *testing.T, tool module.Tool) module.Toolbox {
	t.Helper()

	database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		err := database.Close()
		if err != nil {
			t.Errorf("close the database: %v", err)
		}
	})

	var tools module.Toolbox

	_, err = module.Build(t.Context(), module.Host{Database: database, Log: slog.New(slog.DiscardHandler)},
		func(context.Context, module.Host) (module.Module, error) {
			return module.Module{Tools: []module.Tool{tool}, Equip: func(all module.Toolbox) { tools = all }}, nil
		})
	if err != nil {
		t.Fatal(err)
	}

	return tools
}

func TestACostCountsEachKindOfToken(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		model string
		took  object
		want  ai.Dollars
	}{
		"each kind": {
			model: "claude-haiku-5-5",
			took: object{
				"input_tokens": 10_000, "cache_creation_input_tokens": 10_000, "cache_read_input_tokens": 10_000,
				"output_tokens": 1000, "server_tool_use": object{"web_search_requests": 2},
			},
			want: 1000 + 1250 + 100 + 500 + ai.Cents(2),
		},
		"a part of a millionth": {model: "claude-haiku-5-5", took: object{"input_tokens": 1}, want: 1},
		"a long prompt": {
			model: "claude-haiku-5-5", took: object{"input_tokens": 1000, "cache_read_input_tokens": 100_000}, want: 5500,
		},
		"a long prompt at one price": {
			model: "claude-opus-5-6", took: object{"input_tokens": 200_000}, want: 800_000,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := modelThat(t, test.model, func(request) object { return says("Hello.", test.took) })

			reply, err := model.Answer(t.Context(), ai.Prompt{Asked: ai.Question{Text: "hi"}})
			if err != nil {
				t.Fatal(err)
			}

			if reply.Usage.Cost != test.want {
				t.Errorf("it cost %d, want %d", reply.Usage.Cost, test.want)
			}
		})
	}
}

func TestALongConversationShowsOnlyItsNewestPictures(t *testing.T) {
	t.Parallel()

	model := modelThat(t, "claude-haiku-5-5", func(sent request) object {
		var seen []string

		for _, turn := range sent.Messages {
			for _, block := range turn.Content {
				seen = append(seen, block.Text+string(block.Source.Data))
			}
		}

		return says(strings.Join(seen, " | "), object{})
	})

	names := []string{"a", "b", "c", "d"}
	past := make([]ai.Exchange, 0, len(names))

	for _, name := range names {
		past = append(past, ai.Exchange{
			Question: ai.Question{Picture: ai.Picture{Mime: "image/png", Data: []byte("picture " + name)}},
			Answer:   "answer " + name,
		})
	}

	reply, err := model.Answer(t.Context(), ai.Prompt{Past: past, Asked: past[0].Question})
	if err != nil {
		t.Fatal(err)
	}

	const want = "(There was a picture here.) | answer a | picture b | answer b | " +
		"picture c | answer c | picture d | answer d | picture a"
	if reply.Answer != want {
		t.Errorf("the model was sent %q, want %q", reply.Answer, want)
	}
}

func TestTheModelIsToldWhatItSearchedFor(t *testing.T) {
	t.Parallel()

	model := modelThat(t, "claude-haiku-5-5", func(sent request) object {
		if len(sent.Messages) > 1 {
			asked := sent.Messages[0].Content

			return says(asked[len(asked)-1].Text, object{})
		}

		found := says("", object{})
		found["content"] = []object{
			{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search", "input": object{"query": "dollar today"}},
			{"type": "web_search_tool_result", "tool_use_id": "srvtoolu_1", "content": []object{}},
			{"type": "text", "text": "It is 3.75."},
		}

		return found
	})

	first, err := model.Answer(t.Context(), ai.Prompt{Asked: ai.Question{Text: "how much is a dollar?"}, Search: true})
	if err != nil {
		t.Fatal(err)
	}

	if first.Used.Acted() {
		t.Error("a search counts as something the bot did")
	}

	// A bot keeps the uses in its database between two questions.
	kept, err := first.Used.Value()
	if err != nil {
		t.Fatal(err)
	}

	past := ai.Exchange{Question: first.Question, Answer: first.Answer}

	err = past.Used.Scan(kept)
	if err != nil {
		t.Fatal(err)
	}

	next, err := model.Answer(t.Context(), ai.Prompt{Past: []ai.Exchange{past}, Asked: ai.Question{Text: "are you sure?"}})
	if err != nil {
		t.Fatal(err)
	}

	const want = `(Before you answered this, you searched the web for "dollar today".)`
	if next.Answer != want {
		t.Errorf("the model was told %q, want %q", next.Answer, want)
	}
}

func TestAnExchangeKeepsTheStartOfALongUse(t *testing.T) {
	t.Parallel()

	const long = 3000

	type page struct {
		Text string `about:"What to write"`
	}

	tools := toolboxWith(t, module.Tool{
		Name: "write", Description: "Write a page.", Place: module.InBoth,
		Run: module.Takes(func(_ context.Context, _ module.Request, asked page) (string, error) {
			return strings.Repeat("ñ", len(asked.Text)), nil
		}),
	})

	model := modelThat(t, "claude-haiku-5-5", func(sent request) object {
		if len(sent.Messages) > 1 {
			return says("Done.", object{})
		}

		return object{
			"type": "message", "role": "assistant", "stop_reason": "tool_use", "usage": object{},
			"content": []object{{
				"type": "tool_use", "id": "toolu_1", "name": "write", "input": object{"text": strings.Repeat("a", long)},
			}},
		}
	})

	msg := messaging.Message{Chat: "general", User: "ana"}

	reply, err := model.Answer(t.Context(), ai.Prompt{
		Asked: ai.Question{Text: "write"}, Tools: tools, Message: msg, Chat: messaging.NewUnaskedChat(nil, msg),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(reply.Used) != 1 || !reply.Used.Acted() {
		t.Fatalf("the answer used %+v, want one tool", reply.Used)
	}

	kept := reply.Used[0]
	if string(kept.Input) != "{}" || len(kept.Result) > long || !strings.HasPrefix(kept.Result, "ññ") {
		t.Errorf("the exchange keeps %q and %q", kept.Input, kept.Result)
	}
}
