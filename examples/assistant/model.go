package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	// maxTokens also covers what the model thinks before it answers.
	maxTokens = 8000

	instructions = "You are a member of a group chat. Answer in the language of the question, " +
		"in a few short sentences of plain text."
)

var errNoAnswer = errors.New("the model gave no answer")

type model struct {
	client anthropic.Client
	name   string
}

func newModel(key, url, name string) model {
	return model{
		client: anthropic.NewClient(option.WithAPIKey(key), option.WithBaseURL(url)),
		name:   name,
	}
}

func (m model) complete(ctx context.Context, history []exchange, question string) (string, error) {
	turns := make([]anthropic.MessageParam, 0, 2*len(history)+1)
	for _, past := range history {
		turns = append(turns,
			anthropic.NewUserMessage(anthropic.NewTextBlock(past.question)),
			anthropic.NewAssistantMessage(anthropic.NewTextBlock(past.answer)),
		)
	}

	reply, err := m.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     m.name,
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: instructions}},
		Messages:  append(turns, anthropic.NewUserMessage(anthropic.NewTextBlock(question))),
	})
	if err != nil {
		return "", fmt.Errorf("ask the model: %w", err)
	}

	var text strings.Builder

	for i := range reply.Content {
		if part, ok := reply.Content[i].AsAny().(anthropic.TextBlock); ok {
			text.WriteString(part.Text)
		}
	}

	answer := strings.TrimSpace(text.String())
	if answer == "" || reply.StopReason == anthropic.StopReasonRefusal {
		return "", fmt.Errorf("%w: it stopped with %q", errNoAnswer, reply.StopReason)
	}

	return answer, nil
}
