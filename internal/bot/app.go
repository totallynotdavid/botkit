package bot

import (
	"context"
	"fmt"
)

// App handles messages the runtime accepted. Apps are built in cmd with their
// dependencies, so there is no Init or Env grab-bag.
//
// ctx is cancelled when the runtime stops. After a session ends,
// context.Cause(ctx) is the *SessionEndedError.
type App interface {
	Handle(ctx context.Context, m Message, c *Chat) error
}

// Selective is an optional App interface for a bot that reads chats where most
// messages are not meant for it. The runtime drops a message the app does not
// want before it counts against the author's rate limit. Wants runs on the
// connection's goroutine and must not block.
type Selective interface {
	Wants(m Message) bool
}

// JoinHandler is an optional App interface for a bot that greets new members.
// c sends to the community's lobby.
type JoinHandler interface {
	HandleJoin(ctx context.Context, join MemberJoined, c *Chat) error
}

// Chat is what an App uses to answer the event it is handling. The runtime
// builds one per event around the Transport it was given. Once the session has
// ended, every method fails with the session's *SessionEndedError.
type Chat struct {
	client Transport
	msg    Message
	// ended returns the session's end, or nil while it lasts.
	ended func() *SessionEndedError
}

// Send answers the message with text.
func (c *Chat) Send(ctx context.Context, text string) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = ReplyText(ctx, c.client, c.msg, text)
	if err != nil {
		return fmt.Errorf("send text: %w", err)
	}

	return nil
}

// SendTo sends text to another chat, such as a channel of the community.
func (c *Chat) SendTo(ctx context.Context, recipient Address, text string) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = c.client.SendText(ctx, recipient, text)
	if err != nil {
		return fmt.Errorf("send text: %w", err)
	}

	return nil
}

// Community returns the operations of the community the event came from, or
// ErrNoCommunity.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (c *Chat) Community() (Community, error) {
	err := c.check()
	if err != nil {
		return nil, err
	}

	if host, joined := c.client.(CommunityHost); joined {
		community, hostErr := host.CommunityOf(c.msg.Community)
		if hostErr != nil {
			return nil, fmt.Errorf("find the community: %w", hostErr)
		}

		return community, nil
	}

	community, ok := c.client.(Community)
	if !ok {
		return nil, ErrNoCommunity
	}

	return community, nil
}

// SendImage answers the message with img.
func (c *Chat) SendImage(ctx context.Context, img Image) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = ReplyImage(ctx, c.client, c.msg, img)
	if err != nil {
		return fmt.Errorf("send image: %w", err)
	}

	return nil
}

// React sets emoji as the bot's reaction to the message being handled. An
// empty emoji removes it.
func (c *Chat) React(ctx context.Context, emoji string) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = c.client.React(ctx, c.msg, emoji)
	if err != nil {
		return fmt.Errorf("react: %w", err)
	}

	return nil
}

// Download fetches the bytes of an attachment of a received message.
func (c *Chat) Download(ctx context.Context, media *Media) ([]byte, error) {
	err := c.check()
	if err != nil {
		return nil, err
	}

	data, err := c.client.Download(ctx, media)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}

	return data, nil
}

// check returns an error rather than a *SessionEndedError so a nil result is
// a nil error, not a non-nil interface.
func (c *Chat) check() error {
	end := c.ended()
	if end != nil {
		return end
	}

	return nil
}
