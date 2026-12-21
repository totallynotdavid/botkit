package main

import (
	"context"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

const (
	// keep is how long a reply to an answer still continues its thread.
	keep         = 30 * 24 * time.Hour
	cleanupEvery = 24 * time.Hour
	saveTimeout  = 5 * time.Second

	defaultTimeout = 2 * time.Minute
)

type assistant struct {
	model   model
	threads threads
	timeout time.Duration
}

func newAssistant(ctx context.Context, host module.Host) (module.Module, error) {
	bot := &assistant{
		model: newModel(
			host.Env.Required("ASSISTANT_API_KEY"),
			host.Env.String("ASSISTANT_API_URL", "https://api.anthropic.com"),
			host.Env.String("ASSISTANT_MODEL", "claude-opus-5-6"),
		),
		threads: threads{database: host.Database},
		timeout: host.Env.Duration("ASSISTANT_TIMEOUT", defaultTimeout, time.Second),
	}

	err := bot.threads.prepare(ctx)
	if err != nil {
		return module.Module{}, err
	}

	return module.Module{
		Wants:     messaging.Message.ForBot,
		OnMessage: bot.answer,
		Jobs:      []module.Job{{Name: "forget old threads", Every: cleanupEvery, Run: bot.forget}},
	}, nil
}

func (a *assistant) answer(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	history, err := a.history(ctx, msg)
	if err != nil {
		return err
	}

	question := ask(msg, len(history) > 0)
	if question == "" {
		return chat.Send(ctx, "Write your question next to my name.")
	}

	sent, err := chat.Post(ctx, "Thinking...")
	if err != nil {
		return err
	}

	thinking, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	text, failure := a.model.complete(thinking, history, question)
	if failure != nil {
		_, err = chat.Edit(ctx, sent, "I could not answer that. Try again later.")
		if err != nil {
			return fmt.Errorf("%w; and telling the user: %w", failure, err)
		}

		return failure
	}

	sent, err = chat.Edit(ctx, sent, text)
	if err != nil {
		return err
	}

	// The user has the answer by now, so a stopping bot still saves it.
	saving, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancelSave()

	return a.threads.save(saving, sent, msg, exchange{question: question, answer: text})
}

// history is the thread that msg continues by replying to an answer.
func (a *assistant) history(ctx context.Context, msg messaging.Message) ([]exchange, error) {
	if msg.Quoted == nil {
		return nil, nil
	}

	return a.threads.upTo(ctx, msg.Chat, msg.Quoted.ID)
}

// ask is what the model reads for msg. The message it replies to is part of the
// question, unless the thread has it already.
func ask(msg messaging.Message, inThread bool) string {
	text := msg.WithoutTag()
	if inThread || msg.Quoted == nil || msg.Quoted.Text == "" {
		return text
	}

	return fmt.Sprintf("I am replying to this message:\n%s\n\n%s", msg.Quoted.Text, text)
}

func (a *assistant) forget(ctx context.Context, _ messaging.Transport, now time.Time) error {
	return a.threads.forget(ctx, now.Add(-keep))
}
