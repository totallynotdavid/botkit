package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/risinghq/botkit/messaging"
)

// pressPrefix starts the ID of the message for a pressed button. The rest is the
// ID of the callback query, which is what a mark answers.
const pressPrefix = "press:"

// SendButtons sends text with one button per row, so their labels are not cut.
func (c *Client) SendButtons(
	ctx context.Context, recipient messaging.Address, text string, buttons []messaging.Button,
) error {
	dest, api, err := c.reach(recipient)
	if err != nil {
		return err
	}

	rows := make([][]models.InlineKeyboardButton, 0, len(buttons))
	for _, button := range buttons {
		rows = append(rows, []models.InlineKeyboardButton{{Text: button.Label, CallbackData: button.Command}})
	}

	_, err = retry(ctx, func() (*models.Message, error) {
		return api.SendMessage(ctx, &telegram.SendMessageParams{
			ChatID: dest.chat, MessageThreadID: dest.topic, Text: text,
			ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: rows},
		})
	})
	if err != nil {
		return fmt.Errorf("send buttons to %s: %w", recipient, err)
	}

	return nil
}

// onPress delivers the command of a pressed button as written by who pressed it.
func (s *session) onPress(ctx context.Context, query *models.CallbackQuery) {
	msg := pressed(query)
	if msg == nil || query.From.IsBot {
		return
	}

	s.learn(ctx, msg)

	read := s.message(msg)
	read.ID, read.Pressed = pressPrefix+query.ID, true
	s.emit(messaging.MessageReceived{Message: read})
}

// pressed is the message a press stands for, in the chat of the button. It is
// nil when Telegram does not say which chat that is.
func pressed(query *models.CallbackQuery) *models.Message {
	msg := &models.Message{From: &query.From, Text: query.Data, Date: int(time.Now().Unix())}

	switch at := query.Message; {
	case at.Message != nil:
		msg.Chat = at.Message.Chat
		msg.IsTopicMessage, msg.MessageThreadID = at.Message.IsTopicMessage, at.Message.MessageThreadID
	case at.InaccessibleMessage != nil:
		msg.Chat = at.InaccessibleMessage.Chat
	default:
		return nil
	}

	return msg
}

// answerPress stops the button's spinner and shows emoji to who pressed it.
// Telegram takes one answer to a press, so a later mark is dropped.
func (c *Client) answerPress(ctx context.Context, recipient messaging.Address, press, emoji string) error {
	_, api, err := c.reach(recipient)
	if err != nil {
		return err
	}

	_, err = api.AnswerCallbackQuery(ctx, &telegram.AnswerCallbackQueryParams{
		CallbackQueryID: strings.TrimPrefix(press, pressPrefix), Text: emoji,
	})
	if err != nil {
		c.log.Debug("could not answer a pressed button", slog.Any("error", err))
	}

	return nil
}
