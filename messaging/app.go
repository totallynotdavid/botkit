package messaging

import (
	"context"
	"errors"
	"fmt"
)

// ErrStopping is returned by Chat.Go once the runtime is on its way out.
var ErrStopping = errors.New("the bot is stopping")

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
	// background runs work as Go says.
	background func(name string, work func(ctx context.Context) error) error
}

// NewChat returns the Chat for one event: msg arrived on transport. ended
// returns the session's end, or nil while it lasts, and background runs work as
// Chat.Go says. Only a runtime calls it.
func NewChat(
	transport Transport, msg Message,
	ended func() *SessionEndedError,
	background func(name string, work func(ctx context.Context) error) error,
) *Chat {
	return &Chat{client: transport, msg: msg, ended: ended, background: background}
}

// Go runs work that outlasts the answer to the message, such as staying in a
// call. It does not count against Options.MaxInFlight. The runtime cancels ctx
// and waits for work when it stops, and logs its error under name. The methods
// of c still work inside it. Go returns an error when the runtime has stopped.
func (c *Chat) Go(name string, work func(ctx context.Context) error) error {
	err := c.check()
	if err != nil {
		return err
	}

	return c.background(name, work)
}

// Send answers the message with text.
func (c *Chat) Send(ctx context.Context, text string) error {
	_, err := c.Post(ctx, text)

	return err
}

// Post is Send for an answer that Edit changes later.
func (c *Chat) Post(ctx context.Context, text string) (Sent, error) {
	err := c.check()
	if err != nil {
		return Sent{}, err
	}

	sent, err := ReplyText(ctx, c.client, c.msg, text)
	if err != nil {
		return sent, fmt.Errorf("send text: %w", err)
	}

	return sent, nil
}

// Edit replaces the text of an answer and returns the answer to pass to the
// next Edit.
func (c *Chat) Edit(ctx context.Context, sent Sent, text string) (Sent, error) {
	err := c.check()
	if err != nil {
		return sent, err
	}

	edited, err := c.client.EditText(ctx, sent, text)
	if err != nil {
		return edited, fmt.Errorf("edit text: %w", err)
	}

	return edited, nil
}

// SendTo sends text to another chat, such as a channel of the community.
func (c *Chat) SendTo(ctx context.Context, recipient Address, text string) error {
	err := c.check()
	if err != nil {
		return err
	}

	_, err = c.client.SendText(ctx, recipient, text)
	if err != nil {
		return fmt.Errorf("send text: %w", err)
	}

	return nil
}

// Publish sends news to another chat and to its followers. See Publisher.
func (c *Chat) Publish(ctx context.Context, recipient Address, text string) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = Publish(ctx, c.client, recipient, text)
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}

	return nil
}

// CommunityOf returns the operations of another community, on any service the
// bot runs on, or ErrNoCommunity. The service checks no permission of the
// message's author there unless the app asks it to with Authorize.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (c *Chat) CommunityOf(community Address) (Community, error) {
	err := c.check()
	if err != nil {
		return nil, err
	}

	return CommunityAt(c.client, community)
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

	return CommunityAt(c.client, c.msg.Community)
}

// Service returns what the service the event came from can do outside any one
// community, such as a Founder. It also works in a direct chat.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (c *Chat) Service() (Community, error) {
	err := c.check()
	if err != nil {
		return nil, err
	}

	return CommunityAt(c.client, c.msg.Chat)
}

// FindBroadcast finds a public feed by its link, on any service the bot runs
// on, or returns ErrNoBroadcasts. See Broadcasts.
func (c *Chat) FindBroadcast(ctx context.Context, link string) (Broadcast, error) {
	err := c.check()
	if err != nil {
		return Broadcast{}, err
	}

	feeds, ok := c.client.(Broadcasts)
	if !ok {
		return Broadcast{}, ErrNoBroadcasts
	}

	found, err := feeds.FindBroadcast(ctx, link)
	if err != nil {
		return Broadcast{}, fmt.Errorf("find broadcast: %w", err)
	}

	return found, nil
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

// SendSticker answers the message with sticker.
func (c *Chat) SendSticker(ctx context.Context, sticker Sticker) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = ReplySticker(ctx, c.client, c.msg, sticker)
	if err != nil {
		return fmt.Errorf("send sticker: %w", err)
	}

	return nil
}

// SendAudio answers the message with audio.
func (c *Chat) SendAudio(ctx context.Context, audio Audio) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = ReplyAudio(ctx, c.client, c.msg, audio)
	if err != nil {
		return fmt.Errorf("send audio: %w", err)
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
