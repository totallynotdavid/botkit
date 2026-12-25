package messaging

import (
	"context"
	"fmt"
)

// Notifier is an optional Transport interface for a service where a message in a
// group can notify a member whom its text does not name.
type Notifier interface {
	// NotifyText is ReplyText, and notifies the sender of msg.
	NotifyText(ctx context.Context, msg Message, text string) (Sent, error)
}

// ReadMarker is an optional Transport interface for a service that shows people
// which of their messages the bot has read.
type ReadMarker interface {
	MarkRead(ctx context.Context, msg Message) error
}

// Notify is Post for an answer that also notifies who wrote the message, where
// the service is a Notifier.
func (c *Chat) Notify(ctx context.Context, text string) (Sent, error) {
	err := c.check()
	if err != nil {
		return Sent{}, err
	}

	service, err := ServiceFor(c.client, c.msg.Chat)
	if err != nil {
		return Sent{}, err
	}

	notifier, ok := service.(Notifier)
	if !ok {
		return c.Post(ctx, text)
	}

	sent, err := notifier.NotifyText(ctx, c.msg, text)
	if err != nil {
		return sent, fmt.Errorf("send text: %w", err)
	}

	return sent, nil
}

// MarkRead shows that the bot has read the message. It does nothing on a service
// that is no ReadMarker.
func (c *Chat) MarkRead(ctx context.Context) error {
	err := c.check()
	if err != nil {
		return err
	}

	service, err := ServiceFor(c.client, c.msg.Chat)
	if err != nil {
		return err
	}

	marker, ok := service.(ReadMarker)
	if !ok {
		return nil
	}

	err = marker.MarkRead(ctx, c.msg)
	if err != nil {
		return fmt.Errorf("mark the message as read: %w", err)
	}

	return nil
}
