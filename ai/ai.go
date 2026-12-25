// Package ai asks Claude for an answer, and lets it use the tools of a bot. A bot
// decides what the AI is told, what of a conversation it sees, and what becomes of
// the answer.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// maxTokens also covers what the model thinks before it answers.
	maxTokens = 8000
	// maxSearches bounds what one request may search.
	maxSearches = 2
	// maxRequests bounds how often an answer goes on after a pause or a tool.
	maxRequests = 6

	askAgain = "(You wrote nothing, and the person still waits. Answer now.)"
)

// ErrNoAnswer is the error of an answer that the model did not give.
var ErrNoAnswer = errors.New("the model gave no answer")

// Model is a Claude model and what it costs.
type Model struct {
	client anthropic.Client
	name   string
	price  price
}

// New returns the model with that name at the API at address. It fails for a model
// whose price it does not know.
func New(key, address, name string) (Model, error) {
	cost, err := priceOf(name)
	if err != nil {
		return Model{}, err
	}

	return Model{
		client: anthropic.NewClient(option.WithAPIKey(key), option.WithBaseURL(address)),
		name:   name,
		price:  cost,
	}, nil
}

// Prompt is all that the model gets for one answer.
type Prompt struct {
	// Rules are the same for every chat, so that all of them share one cached
	// prompt. The guides of the modules follow them.
	Rules string
	// Situation is what else to say to the model, and may differ each time. What
	// the modules know of the chat follows it.
	Situation string

	Past  []Exchange
	Asked Question
	// Zone is that of the times that the model reads. Nil is UTC.
	Zone *time.Location

	// Tools are those of the bot, as Equip gave them. The model gets the ones that
	// the chat of Message has, and uses them for who wrote it.
	Tools   module.Toolbox
	Message messaging.Message
	Chat    *messaging.Chat
	// Search lets the model search the web, which costs money for each search.
	Search bool

	// Silent is set when an answer without any text is fine.
	Silent bool
}

// Reply is what came of a Prompt.
type Reply struct {
	// Exchange has an empty Answer when a tool gave it.
	Exchange

	// Sources are the sites that the answer cites.
	Sources []Source
	// Usage is also set when the answer failed.
	Usage Usage
}

// Answer asks the model. A module that fails to say what it knows ends the answer
// before it costs anything, and so does any error of a tool but a refusal after
// it did.
func (m Model) Answer(ctx context.Context, prompt Prompt) (Reply, error) {
	here, err := prompt.Tools.In(ctx, prompt.Message.Chat)
	if err != nil {
		return Reply{}, err
	}

	prompt.Tools = here

	known, err := here.Known(ctx, prompt.Message.Chat)
	if err != nil {
		return Reply{}, err
	}

	answering := &answering{
		model: m, prompt: prompt, request: m.request(prompt, known), silent: prompt.Silent,
		reply: Reply{Exchange: Exchange{Question: prompt.Asked}},
	}

	err = answering.run(ctx)

	reply := answering.reply
	reply.Used = reply.Used.shortened()

	return reply, err
}

func (m Model) request(prompt Prompt, known string) anthropic.MessageNewParams {
	var system []anthropic.TextBlockParam

	// The first mark caches the tools and the rules for every chat, and the second
	// one the conversation.
	if rules := join("\n", append([]string{prompt.Rules}, prompt.Tools.Guides()...)...); rules != "" {
		system = append(system, anthropic.TextBlockParam{Text: rules, CacheControl: anthropic.NewCacheControlEphemeralParam()})
	}

	if situation := join("\n\n", prompt.Situation, known); situation != "" {
		system = append(system, anthropic.TextBlockParam{Text: situation})
	}

	return anthropic.MessageNewParams{
		Model:        m.name,
		MaxTokens:    maxTokens,
		System:       system,
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
		Messages:     conversation(prompt.Past, prompt.Asked, prompt.Zone),
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		Tools:        offered(prompt.Tools, prompt.Search),
	}
}

// join leaves out the texts that are empty.
func join(between string, texts ...string) string {
	return strings.Join(slices.DeleteFunc(texts, func(text string) bool { return text == "" }), between)
}

// offered is what the API is told of the tools.
func offered(tools module.Toolbox, search bool) []anthropic.ToolUnionParam {
	all := tools.Tools()
	offered := make([]anthropic.ToolUnionParam, 0, len(all))

	for index := range all {
		tool := &all[index]
		properties, required := tool.Run.Schema()

		offered = append(offered, anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
			Name:        tool.Name,
			Description: anthropic.String(tool.Description),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: properties, Required: required},
		}})
	}

	if !search {
		return offered
	}

	return append(offered, anthropic.ToolUnionParam{
		OfWebSearchTool20260318: &anthropic.WebSearchTool20260318Param{
			MaxUses: anthropic.Int(maxSearches),
			// The model calls the search itself. Otherwise it writes code that does,
			// which took more tokens and more searches when measured.
			AllowedCallers: []string{"direct"},
		},
	})
}

// answering is an answer on its way, over as many requests as it takes.
type answering struct {
	model   Model
	prompt  Prompt
	request anthropic.MessageNewParams
	silent  bool
	text    written
	reply   Reply
}

func (a *answering) run(ctx context.Context) error {
	for range maxRequests {
		message, err := a.model.client.Messages.New(ctx, a.request)
		if err != nil {
			a.reply.Usage.Cost += a.model.lost(err)

			return fmt.Errorf("ask the model: %w", err)
		}

		a.reply.Usage.add(message.Usage, a.model.price)
		a.text.add(message.Content)
		a.reply.Used = append(a.reply.Used, searchesIn(message.Content)...)
		a.reply.Answer, a.reply.Sources = a.text.String(), a.text.sources

		more, err := a.goOn(ctx, message)
		if err != nil {
			return err
		}

		if len(more) > 0 {
			a.request.Messages = append(a.request.Messages, more...)

			continue
		}

		if a.empty() || message.StopReason == anthropic.StopReasonRefusal {
			return fmt.Errorf("%w: it stopped with %q", ErrNoAnswer, message.StopReason)
		}

		return nil
	}

	return fmt.Errorf("%w: it did not finish in %d requests", ErrNoAnswer, maxRequests)
}

// searchesIn are the searches of the web that the API made for the model.
func searchesIn(content []anthropic.ContentBlockUnion) Uses {
	var searches Uses

	for index := range content {
		if _, ok := content[index].AsAny().(anthropic.ServerToolUseBlock); !ok {
			continue
		}

		var asked struct {
			Query string `json:"query"`
		}

		// A search that cannot be read is only missing from what is kept.
		err := json.Unmarshal(content[index].Input, &asked)
		if err == nil && asked.Query != "" {
			searches = append(searches, Use{Searched: asked.Query})
		}
	}

	return searches
}

// empty reports whether neither the model nor a tool gave an answer.
func (a *answering) empty() bool { return a.reply.Answer == "" && !a.reply.Used.Acted() }

// goOn returns the messages to send before the model can finish its answer. There
// are none when it is done.
func (a *answering) goOn(ctx context.Context, message *anthropic.Message) ([]anthropic.MessageParam, error) {
	switch message.StopReason {
	case anthropic.StopReasonPauseTurn:
		return []anthropic.MessageParam{message.ToParam()}, nil
	case anthropic.StopReasonToolUse:
		results, err := a.use(ctx, message.Content)
		if err != nil {
			return nil, err
		}

		return []anthropic.MessageParam{message.ToParam(), anthropic.NewUserMessage(results...)}, nil
	case anthropic.StopReasonEndTurn:
		if a.silent || !a.empty() {
			return nil, nil
		}

		// Now and then the model stops before it writes anything. The same request
		// would end the same way, so it gets one more message, once.
		a.silent = true

		return []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(askAgain))}, nil
	case anthropic.StopReasonMaxTokens, anthropic.StopReasonStopSequence, anthropic.StopReasonRefusal,
		anthropic.StopReasonModelContextWindowExceeded, anthropic.StopReasonSchemaEnforcementFailed:
	}

	return nil, nil
}

// use uses the tools that the model called, and returns what it reads of them.
func (a *answering) use(ctx context.Context, content []anthropic.ContentBlockUnion) ([]anthropic.ContentBlockParamUnion, error) {
	var results []anthropic.ContentBlockParamUnion

	for index := range content {
		call, ok := content[index].AsAny().(anthropic.ToolUseBlock)
		if !ok {
			continue
		}

		// Any error but a refusal ends the answer.
		result, err := a.prompt.Tools.Use(ctx, a.prompt.Message, a.prompt.Chat, call.Name, call.Input)

		refusal, refused := errors.AsType[*messaging.RefusalError](err)
		if refused {
			result = refusal.Text
		} else if err != nil {
			return nil, fmt.Errorf("use the tool %q: %w", call.Name, err)
		}

		a.reply.Used = append(a.reply.Used, Use{
			ID: call.ID, Tool: call.Name, Input: call.Input, Result: result, Refused: refused,
		})
		results = append(results, anthropic.NewToolResultBlock(call.ID, result, refused))
	}

	return results, nil
}
