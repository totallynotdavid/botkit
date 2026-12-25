package discord

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/rest"

	"github.com/risinghq/botkit/messaging"
)

// rowButtons is how many buttons Discord puts in a row.
const rowButtons = 5

func buttonMessages(text string, buttons []messaging.Button) []api.MessageCreate {
	messages := textMessages(text)

	rows := make([]api.LayoutComponent, 0, len(buttons)/rowButtons+1)

	for row := range slices.Chunk(buttons, rowButtons) {
		shown := make([]api.ActionRowSubComponent, 0, len(row))
		for _, button := range row {
			shown = append(shown, api.NewSecondaryButton(button.Label, button.Command))
		}

		rows = append(rows, api.NewActionRow(shown...))
	}

	messages[len(messages)-1].Components = rows

	return messages
}

// SendButtons sends text with buttons to the channel recipient.
func (c *Client) SendButtons(
	ctx context.Context, recipient messaging.Address, text string, buttons []messaging.Button,
) error {
	_, err := c.send(ctx, recipient, buttonMessages(text, buttons))
	if err != nil {
		return fmt.Errorf("send buttons to %s: %w", recipient, err)
	}

	return nil
}

// ReplyButtons answers a slash command or a press in its own message.
func (c *Client) ReplyButtons(
	ctx context.Context, msg messaging.Message, text string, buttons []messaging.Button,
) error {
	asked := c.interactions.get(msg.ID)
	if asked == nil {
		return c.SendButtons(ctx, msg.Chat, text, buttons)
	}

	_, err := c.answer(ctx, asked, buttonMessages(text, buttons))

	return err
}

// onPress delivers the command of a pressed button as written by who pressed it.
// Only they see what answers it, so a channel does not fill with the answers to
// a button that stays there. Discord shows nothing until then, because not every
// press gets an answer.
func (c *Client) onPress(running *session, event *events.ComponentInteractionCreate) {
	data, isButton := event.Data.(api.ButtonInteractionData)
	if !isButton {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), deferTimeout)
	defer cancel()

	err := event.Respond(api.InteractionResponseTypeDeferredUpdateMessage, nil, rest.WithCtx(ctx))
	if err != nil {
		c.log.Warn("could not accept a pressed button", slog.Any("error", err))

		return
	}

	received := picked(event)
	received.Text, received.Pressed = data.CustomID(), true

	c.interactions.add(received.ID, &interaction{
		application: event.ApplicationID(), token: event.Token(), expires: time.Now().Add(answerLifetime),
		private: true,
	})

	running.emit(messaging.MessageReceived{Message: received})
}
