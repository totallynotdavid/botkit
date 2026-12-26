package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/features/assistant/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

const (
	// maxExchanges bounds what a long thread costs.
	maxExchanges = 20
	// pause ends a conversation in which nobody replies to a message. The API
	// caches a thread for as long, so to go on with one costs little.
	pause = 5 * time.Minute
)

// thread is what was said before a message, oldest first. last is the ID of its
// newest exchange, or 0 without one.
type thread struct {
	exchanges []ai.Exchange
	last      int64
}

func (t thread) found() bool { return t.last != 0 }

type threads struct {
	store *tables.Store
}

// behind is the thread that msg continues.
func (t threads) behind(ctx context.Context, msg messaging.Message) (thread, error) {
	last, err := t.before(ctx, msg)
	if errors.Is(err, sql.ErrNoRows) {
		return thread{}, nil
	}

	if err != nil {
		return thread{}, fmt.Errorf("find a thread: %w", err)
	}

	kept, err := t.store.ThreadUpTo(ctx, tables.ThreadUpToParams{Last: last, Most: maxExchanges})
	if err != nil {
		return thread{}, fmt.Errorf("read a thread: %w", err)
	}

	past := thread{last: last}

	for _, one := range kept {
		asked := ai.Question{From: one.Asker, Text: one.Question, At: time.Unix(one.At, 0)}
		asked.Picture.Mime, asked.Picture.Data = one.Mime, one.Picture

		past.exchanges = append(past.exchanges, ai.Exchange{Question: asked, Used: one.Used, Answer: one.Answer})
	}

	return past, nil
}

// before is the ID of the exchange that msg follows. A reply follows the one of its
// answer. Any other message follows the last one of the chat, whoever asked, because
// people answer a question of the bot without replying to it.
func (t threads) before(ctx context.Context, msg messaging.Message) (int64, error) {
	if msg.Quoted != nil {
		return t.store.ExchangeOfMessage(ctx, tables.ExchangeOfMessageParams{Chat: msg.Chat, Message: msg.Quoted.ID})
	}

	return t.store.LastExchangeSince(ctx, tables.LastExchangeSinceParams{Chat: msg.Chat, At: msg.Time.Add(-pause).Unix()})
}

// save keeps the exchange that msg started and sent answered, after parent.
func (t threads) save(
	ctx context.Context, msg messaging.Message, sent messaging.Sent, parent int64, made ai.Exchange,
) error {
	asked := made.Question

	err := t.store.Together(ctx, func(change *tables.Queries) error {
		exchange, err := change.AddExchange(ctx, tables.AddExchangeParams{
			Chat: msg.Chat, Parent: parent, Asker: asked.From, Question: asked.Text,
			Mime: asked.Picture.Mime, Picture: asked.Picture.Data, Used: made.Used, Answer: made.Answer, At: asked.At.Unix(),
		})
		if err != nil {
			return err
		}

		for _, message := range sent.IDs {
			err := change.AddMessage(ctx, tables.AddMessageParams{Chat: msg.Chat, Message: message, Exchange: exchange})
			if err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("save an exchange: %w", err)
	}

	return nil
}
