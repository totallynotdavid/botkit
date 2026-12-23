package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// keep is how long a reply to an answer still continues its thread.
	keep         = 30 * 24 * time.Hour
	cleanupEvery = 24 * time.Hour
	saveTimeout  = 5 * time.Second

	defaultTimeout        = 3 * time.Minute
	defaultPersonCents    = 10
	defaultCommunityCents = 300
)

type assistant struct {
	model    model
	threads  threads
	memories memories
	spending spending
	timeout  time.Duration
	log      *slog.Logger
}

func newAssistant(ctx context.Context, host module.Host) (module.Module, error) {
	name := host.Env.String("ASSISTANT_MODEL", "claude-haiku-5-5")

	cost, unknown := priceOf(name)

	bot := &assistant{
		model: newModel(
			host.Env.Required("ASSISTANT_API_KEY"),
			host.Env.String("ASSISTANT_API_URL", "https://api.anthropic.com"),
			name, cost,
		),
		threads:  threads{database: host.Database},
		memories: memories{database: host.Database},
		spending: spending{
			database:  host.Database,
			price:     cost,
			person:    cents(host.Env.Int("ASSISTANT_PERSON_CENTS_PER_DAY", defaultPersonCents, 1)),
			community: cents(host.Env.Int("ASSISTANT_COMMUNITY_CENTS_PER_MONTH", defaultCommunityCents, 1)),
		},
		timeout: host.Env.Duration("ASSISTANT_TIMEOUT", defaultTimeout, time.Second),
		log:     host.Log,
	}

	// Only now, so that the bot names every other bad setting with this one.
	if unknown != nil {
		return module.Module{}, fmt.Errorf("ASSISTANT_MODEL: %w", unknown)
	}

	_, err := host.Database.ExecContext(ctx, threadsSchema+spendingSchema+memoriesSchema)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the tables: %w", err)
	}

	return module.Module{
		Commands: []module.Command{{
			Name:        "spent",
			Description: "Show how much of the limits you and this community have used",
			Usage:       "spent",
			Place:       module.InBoth,
			Run:         bot.spent,
		}, {
			Name:        "memories",
			Description: "Show what I remember in this chat",
			Usage:       "memories",
			Place:       module.InBoth,
			Run:         bot.recall,
		}, {
			Name:        "reset",
			Description: "Forget the conversations of this chat, and keep the memories",
			Usage:       "reset",
			Place:       module.InBoth,
			Run:         bot.reset,
		}},
		Wants:     messaging.Message.ForBot,
		OnMessage: bot.answer,
		OnMove:    moveSpending,
		OnDelete:  deleteChat,
		Jobs:      []module.Job{{Name: "forget old threads", Every: cleanupEvery, Run: bot.forget}},
	}, nil
}

func (a *assistant) answer(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	past, err := a.threads.behind(ctx, msg)
	if err != nil {
		return err
	}

	asked, err := ask(ctx, msg, chat, past.found())
	if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
		return chat.Send(ctx, refusal.Text)
	}

	if err != nil {
		return err
	}

	kept, err := a.memories.of(ctx, msg.Chat)
	if err != nil {
		return err
	}

	hold, err := a.spending.reserve(ctx, msg)
	if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
		return chat.Send(ctx, refusal.Text)
	}

	if err != nil {
		return err
	}

	text, err := a.think(ctx, chat, hold, turn{
		past: past.exchanges, asked: asked, person: msg.PushName, now: msg.Time, memories: kept,
		use: func(ctx context.Context, tool string, input json.RawMessage) (string, error) {
			return a.memories.use(ctx, msg, tool, input)
		},
	})
	if err != nil {
		sendErr := chat.Send(ctx, "I could not answer that. Try again later.")
		if sendErr != nil {
			return fmt.Errorf("%w; and telling the user: %w", err, sendErr)
		}

		return err
	}

	sent, err := chat.Post(ctx, text)
	if err != nil {
		return err
	}

	// The user has the answer by now, so a stopping bot still saves it.
	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	return a.threads.save(saving, msg, sent, past.last, exchange{question: asked, answer: text})
}

// think asks the model while the chat shows that the bot is writing, and puts
// what that cost in place of hold.
func (a *assistant) think(ctx context.Context, chat *messaging.Chat, hold int64, now turn) (string, error) {
	stop := chat.ShowTyping(ctx)
	defer stop()

	thinking, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	text, took, failure := a.model.complete(thinking, now)

	a.log.InfoContext(ctx, "asked the model",
		"dollars", took.cost.String(), "input", took.input, "cached", took.cached, "output", took.output,
		"searches", took.searches, "exchanges", len(now.past), "memories", len(now.memories), "answered", failure == nil)

	// The money is spent whether or not the bot is stopping.
	saving, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancelSave()

	err := a.spending.settle(saving, hold, took.cost)
	if err != nil {
		return "", errors.Join(failure, err)
	}

	return text, failure
}

func (a *assistant) spent(ctx context.Context, req module.Request) error {
	used, err := a.spending.used(ctx, req.Message)
	if err != nil {
		return err
	}

	place := "This community"
	if !req.Message.Group {
		place = "All direct chats"
	}

	return req.Reply(ctx, "You: $%s of $%s in the last 24 hours.\n%s: $%s of $%s in the last 30 days.",
		used.person, a.spending.person, place, used.community, a.spending.community)
}

func (a *assistant) recall(ctx context.Context, req module.Request) error {
	kept, err := a.memories.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if len(kept) == 0 {
		return req.Reply(ctx, "I remember nothing in this chat. Tag me and ask me to remember something.")
	}

	lines := make([]string, 0, len(kept))
	for _, one := range kept {
		lines = append(lines, "- "+one.text)
	}

	return req.Reply(ctx, "%s", strings.Join(lines, "\n"))
}

// reset ends the threads of everyone in the chat, so in a group it takes someone
// who manages it.
func (a *assistant) reset(ctx context.Context, req module.Request) error {
	if req.Message.Group {
		err := req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return err
		}
	}

	err := a.threads.reset(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "I forgot the conversations of this chat. I still have its memories.")
}

func (a *assistant) forget(ctx context.Context, _ messaging.Transport, now time.Time) error {
	return errors.Join(
		a.threads.forget(ctx, now.Add(-keep)),
		a.spending.forget(ctx, now.Add(-communityWindow)),
	)
}

func deleteChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM assistant_exchanges WHERE chat = ?`, place)
	if err != nil {
		return fmt.Errorf("delete the threads of a chat: %w", err)
	}

	_, err = change.ExecContext(ctx, `DELETE FROM assistant_memories WHERE chat = ?`, place)
	if err != nil {
		return fmt.Errorf("delete the memories of a chat: %w", err)
	}

	return nil
}
