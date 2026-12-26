package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

// maxExchanges is how much of its conversation a chat keeps. It has no age,
// because a group goes on where it was after a quiet week.
const maxExchanges = 10

// history is the one conversation that each chat has with the bot, whoever asks.
type history struct{ tables *tables.Store }

// of is the conversation of chat, oldest first.
func (h history) of(ctx context.Context, chat messaging.Address) ([]ai.Exchange, error) {
	rows, err := h.tables.LastExchanges(ctx, tables.LastExchangesParams{Chat: chat, Most: maxExchanges})
	if err != nil {
		return nil, fmt.Errorf("read the conversation: %w", err)
	}

	slices.Reverse(rows)

	return each(rows, func(row *tables.Exchange) ai.Exchange {
		return ai.Exchange{
			Question: ai.Question{At: time.Unix(row.At, 0), From: row.Asker, Text: row.Question},
			Used:     row.Used, Answer: row.Answer,
		}
	}), nil
}

// save adds made to the conversation, without its picture, and drops what is too
// old for it.
func (h history) save(ctx context.Context, msg messaging.Message, made ai.Exchange) error {
	asked := made.Question.WithoutPicture()

	err := h.tables.Together(ctx, func(change *tables.Queries) error {
		return errors.Join(
			change.AddExchange(ctx, tables.AddExchangeParams{
				Chat: msg.Chat, Asker: asked.From, Question: asked.Text, Used: made.Used, Answer: made.Answer, At: asked.At.Unix(),
			}),
			change.KeepExchanges(ctx, tables.KeepExchangesParams{Chat: msg.Chat, Most: maxExchanges}))
	})
	if err != nil {
		return fmt.Errorf("save an exchange: %w", err)
	}

	return nil
}

func deleteConversation(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).RemoveExchangesOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("delete the conversation of a chat: %w", err)
	}

	return nil
}

func (h history) clear(ctx context.Context, chat messaging.Address) error {
	err := h.tables.RemoveExchangesOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("clear the conversation: %w", err)
	}

	return nil
}
