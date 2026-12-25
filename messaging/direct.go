package messaging

import (
	"context"
	"fmt"
)

// DirectMessenger is an optional Transport interface for a service where the
// direct chat with a user has an address of its own, as on Discord. Elsewhere
// it is the user's address.
type DirectMessenger interface {
	DirectChat(ctx context.Context, user Address) (Address, error)
}

// DirectChat is where the bot writes to user alone.
func DirectChat(ctx context.Context, client Transport, user Address) (Address, error) {
	service, err := ServiceFor(client, user)
	if err != nil {
		return "", err
	}

	messenger, ok := service.(DirectMessenger)
	if !ok {
		return user, nil
	}

	chat, err := messenger.DirectChat(ctx, user)
	if err != nil {
		return "", fmt.Errorf("open a direct chat: %w", err)
	}

	return chat, nil
}

// Direct is the direct chat with user, for what only they should read. Like the
// chat of a job, it cannot Ask or Go. Sending fails with a *RefusalError when
// the user does not take messages from the bot.
func (c *Chat) Direct(ctx context.Context, user Address) (*Chat, error) {
	err := c.check()
	if err != nil {
		return nil, err
	}

	chat, err := DirectChat(ctx, c.client, user)
	if err != nil {
		return nil, err
	}

	direct := NewUnaskedChat(c.client, Message{Chat: chat, Sender: user, User: user, Time: c.msg.Time})
	direct.runtime.Ended = c.runtime.Ended

	return direct, nil
}

// Aloud is where to answer the message with what everyone in its chat should
// read. On a service that shows the answer to a pressed button only to the
// presser, that is not the answer.
func (c *Chat) Aloud() *Chat {
	if c.msg.Pressed {
		return c.In(c.msg.Chat)
	}

	return c
}
