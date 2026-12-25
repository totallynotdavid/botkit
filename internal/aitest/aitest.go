// Package aitest is a made-up Claude for the tests of a bot that answers with one.
// A test says what the model does next, and then looks at what it was asked.
package aitest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Request is what the model was asked.
type Request struct {
	// Rules are the same for every chat, and Situation is the rest of the prompt.
	Rules     string
	Situation string
	// Turns are the conversation, oldest first.
	Turns []Turn
	Tools []string
}

// Turn is what the user or the assistant said. A picture reads as "<image/png>",
// and what a tool said is in brackets.
type Turn struct {
	Role, Text string
}

// Last is what the model answers.
func (r Request) Last() string {
	if len(r.Turns) == 0 {
		return ""
	}

	return r.Turns[len(r.Turns)-1].Text
}

// Step is what the model does with one request.
type Step struct {
	blocks []block
	stop   string
	fails  bool
}

type block map[string]any

// Says answers with text, which cites pages.
func Says(text string, pages ...string) Step {
	citations := make([]block, 0, len(pages))
	for _, page := range pages {
		citations = append(citations, block{
			"type": "web_search_result_location", "title": "A page", "url": page, "cited_text": "", "encrypted_index": "x",
		})
	}

	return Step{blocks: []block{{"type": "text", "text": text, "citations": citations}}, stop: "end_turn"}
}

// Nothing ends the answer without a text.
func Nothing() Step { return Step{stop: "end_turn"} }

// Calls uses a tool. The step after it answers what the tool said.
func Calls(tool string, input map[string]any) Step {
	return Step{
		blocks: []block{{"type": "tool_use", "id": "toolu_1", "name": tool, "input": input}},
		stop:   "tool_use",
	}
}

// Fails refuses the request with an error of the API.
func Fails() Step { return Step{fails: true} }

// Model is the made-up model. It is safe for concurrent use.
type Model struct {
	// URL is the address of its API.
	URL string

	tb    testing.TB
	mu    sync.Mutex
	steps []Step
	asked []Request
}

// New starts a model that runs until the test ends.
func New(tb testing.TB) *Model {
	tb.Helper()

	model := &Model{tb: tb}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", model.serve)

	api := httptest.NewServer(mux)
	tb.Cleanup(api.Close)

	model.URL = api.URL

	return model
}

// Next adds what the model does with the next requests, one step for each.
func (m *Model) Next(steps ...Step) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.steps = append(m.steps, steps...)
}

// Asked are all requests until now.
func (m *Model) Asked() []Request {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([]Request(nil), m.asked...)
}

// Heard is the newest request. It fails the test when there is none.
func (m *Model) Heard() Request {
	m.tb.Helper()

	asked := m.Asked()
	if len(asked) == 0 {
		m.tb.Fatal("aitest: the model was not asked")
	}

	return asked[len(asked)-1]
}

func (m *Model) serve(writer http.ResponseWriter, req *http.Request) {
	var sent wire

	err := json.NewDecoder(req.Body).Decode(&sent)
	if err != nil {
		m.tb.Errorf("aitest: read the request: %v", err)
	}

	step := m.take(sent.request())
	if step.fails {
		http.Error(writer, `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`, http.StatusBadRequest)

		return
	}

	writer.Header().Set("Content-Type", "application/json")

	err = json.NewEncoder(writer).Encode(block{
		"type": "message", "role": "assistant", "content": step.blocks, "stop_reason": step.stop,
		"usage": block{"input_tokens": 1, "output_tokens": 1},
	})
	if err != nil {
		m.tb.Errorf("aitest: write the answer: %v", err)
	}
}

// take keeps what was asked and returns the step for it.
func (m *Model) take(asked Request) Step {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.asked = append(m.asked, asked)

	if len(m.steps) == 0 {
		m.tb.Errorf("aitest: the model was asked %q, and the test gave it no step for that", asked.Last())

		return Nothing()
	}

	step := m.steps[0]
	m.steps = m.steps[1:]

	return step
}

// wire is a request as the API gets it.
type wire struct {
	System   []content `json:"system"`
	Messages []struct {
		Role    string    `json:"role"`
		Content []content `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Name string `json:"name"`
	} `json:"tools"`
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text"`
	// Content is what a tool said.
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	Source struct {
		MediaType string `json:"media_type"`
	} `json:"source"`
}

func (w wire) request() Request {
	var asked Request

	for index, part := range w.System {
		if index == 0 {
			asked.Rules = part.Text
		} else {
			asked.Situation += part.Text
		}
	}

	for _, message := range w.Messages {
		lines := make([]string, 0, len(message.Content))
		for index := range message.Content {
			lines = append(lines, message.Content[index].String())
		}

		asked.Turns = append(asked.Turns, Turn{Role: message.Role, Text: strings.Join(lines, "\n")})
	}

	for _, tool := range w.Tools {
		asked.Tools = append(asked.Tools, tool.Name)
	}

	return asked
}

func (c *content) String() string {
	switch c.Type {
	case "image":
		return "<" + c.Source.MediaType + ">"
	case "tool_result":
		var said strings.Builder

		for _, part := range c.Content {
			fmt.Fprintf(&said, "[%s]", part.Text)
		}

		return said.String()
	default:
		return c.Text
	}
}
