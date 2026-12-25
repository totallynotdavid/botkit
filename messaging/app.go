package messaging

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrStopping is returned by Chat.Go once the runtime is on its way out.
	ErrStopping = errors.New("the bot is stopping")
	// ErrNoAnswer is returned by Chat.Ask when the user did not answer in time.
	ErrNoAnswer = errors.New("no answer")
	// ErrUnasked is returned by Chat.Go in a chat of NewUnaskedChat.
	ErrUnasked = errors.New("nobody asked for this work")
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

// Commander is an optional App interface for a bot with commands. It tells them
// from the answers Chat.Ask waits for. IsCommand must not block.
type Commander interface {
	IsCommand(m Message) bool
}

// Observer is an optional App interface for a bot that reads chats without
// answering each message. The runtime gives it every message it accepts, wanted
// or not, one at a time and in the order they came. It counts against nobody's
// rate limit, because it has no Chat to answer with.
type Observer interface {
	Observe(ctx context.Context, m Overheard) error
}

// Overheard is a message as an Observer gets it.
type Overheard struct {
	Message

	chat *Chat
}

// NewOverheard returns the message of chat for an Observer. Only a runtime calls
// it.
func NewOverheard(chat *Chat) Overheard { return Overheard{Message: chat.msg, chat: chat} }

// Download fetches the bytes of an attachment of the message. The next message
// waits for it.
func (o Overheard) Download(ctx context.Context, media *Media) ([]byte, error) {
	return o.chat.Download(ctx, media)
}

// Screener is an optional App interface for a bot that looks at messages before
// anything answers them, such as to remove spam. The runtime screens one
// message at a time, in the order they came, and counts it against nobody's
// rate limit.
type Screener interface {
	// Screens reports whether Screen has anything to do.
	Screens() bool
	// Screen reports whether the bot goes on with m: its commands, its
	// handlers and its Observer. A failed screening lets m through. c cannot
	// Ask or Go, since the next message waits for Screen.
	Screen(ctx context.Context, m Message, c *Chat) (keep bool, err error)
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
	client  Transport
	msg     Message
	runtime Runtime
}

// Runtime is what a Chat needs of the runtime that built it.
type Runtime struct {
	// Ended returns the session's end, or nil while it lasts.
	Ended func() *SessionEndedError
	// Go runs work as Chat.Go says.
	Go func(name string, work func(ctx context.Context) error) error
	// Ask calls send and waits for the answer as Chat.Ask says.
	Ask func(ctx context.Context, send func() error, wait time.Duration) (Message, error)
}

// NewChat returns the Chat for one event: msg arrived on transport. Only a
// runtime calls it.
func NewChat(transport Transport, msg Message, runtime Runtime) *Chat {
	return &Chat{client: transport, msg: msg, runtime: runtime}
}

// NewUnaskedChat returns the Chat for something that the bot says on its own, such
// as in a job. The place is a Message with the chat, its community and the time.
// Nobody is there to answer, so Ask sends no question and fails with ErrNoAnswer,
// and Go starts nothing.
func NewUnaskedChat(transport Transport, place Message) *Chat {
	return NewChat(transport, place, Runtime{
		Ended: func() *SessionEndedError { return nil },
		Go:    func(string, func(context.Context) error) error { return ErrUnasked },
		Ask: func(context.Context, func() error, time.Duration) (Message, error) {
			return Message{}, ErrNoAnswer
		},
	})
}

// Ask sends question and returns the next message the same user writes in the
// same chat, which no other handler gets. A command is not an answer: it runs,
// and the question still waits. The answer may be a picture without text.
//
// It fails with ErrNoAnswer when none comes within wait, or when the bot asks
// that user something newer there. A question lives in memory, so one that waits
// when the bot stops is lost. ctx must be the one the handler got, or come from
// it: that is how the bot serves others while this handler waits.
func (c *Chat) Ask(ctx context.Context, question string, wait time.Duration) (Message, error) {
	err := c.check()
	if err != nil {
		return Message{}, err
	}

	send := func() error {
		_, err := AskText(ctx, c.client, c.msg, question)
		if err != nil {
			return fmt.Errorf("send a question: %w", err)
		}

		return nil
	}

	return c.runtime.Ask(ctx, send, wait)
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

	return c.runtime.Go(name, work)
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

// Delete removes the message for everyone in the chat. See
// Transport.DeleteMessage.
func (c *Chat) Delete(ctx context.Context) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = c.client.DeleteMessage(ctx, c.msg)
	if err != nil {
		return fmt.Errorf("delete the message: %w", err)
	}

	return nil
}

// DeleteQuoted removes the message that this one replies to, if any. See
// Transport.DeleteMessage.
func (c *Chat) DeleteQuoted(ctx context.Context) error {
	err := c.check()
	if err != nil {
		return err
	}

	if c.msg.Quoted == nil {
		return nil
	}

	err = c.client.DeleteMessage(ctx, c.quoted())
	if err != nil {
		return fmt.Errorf("delete the quoted message: %w", err)
	}

	return nil
}

// In is another chat of the same community, for what the bot says there on its
// own. Like the chat of a job, it cannot Ask or Go.
func (c *Chat) In(place Address) *Chat {
	other := NewUnaskedChat(c.client, Message{Chat: place, Community: c.msg.Community, Group: true, Time: c.msg.Time})
	other.runtime.Ended = c.runtime.Ended

	return other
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

// SendPoll answers the message with poll, or with its text on a service without
// polls. A *RefusalError tells the user what is wrong with the poll.
func (c *Chat) SendPoll(ctx context.Context, poll Poll) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = ReplyPoll(ctx, c.client, c.msg, poll)
	if err != nil {
		return fmt.Errorf("send poll: %w", err)
	}

	return nil
}

// SendButtons answers the message with text and buttons under it. A service
// without buttons shows the commands to write instead.
func (c *Chat) SendButtons(ctx context.Context, text string, buttons ...Button) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = ReplyButtons(ctx, c.client, c.msg, text, buttons)
	if err != nil {
		return fmt.Errorf("send buttons: %w", err)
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

// Limits are those of the service of this chat.
func (c *Chat) Limits() (Limits, error) {
	err := c.check()
	if err != nil {
		return Limits{}, err
	}

	return LimitsOf(c.client, c.msg.Chat)
}

// SendFile answers the message with a video or a document. A *RefusalError tells
// the user that it is larger than the File of Limits.
func (c *Chat) SendFile(ctx context.Context, file File) error {
	err := c.check()
	if err != nil {
		return err
	}

	err = ReplyFile(ctx, c.client, c.msg, file)
	if err != nil {
		return fmt.Errorf("send file: %w", err)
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

// ReactQuoted is React for the message that this one replies to, if any.
func (c *Chat) ReactQuoted(ctx context.Context, emoji string) error {
	err := c.check()
	if err != nil {
		return err
	}

	if c.msg.Quoted == nil {
		return nil
	}

	err = c.client.React(ctx, c.quoted(), emoji)
	if err != nil {
		return fmt.Errorf("react to the quoted message: %w", err)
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

// quoted is the message that this one replies to, as the service wants it named.
func (c *Chat) quoted() Message {
	quoted := c.msg.Quoted

	return Message{
		ID: quoted.ID, Chat: c.msg.Chat, Community: c.msg.Community, Group: c.msg.Group,
		Sender: quoted.Sender, User: quoted.User,
	}
}

// check returns an error rather than a *SessionEndedError so a nil result is
// a nil error, not a non-nil interface.
func (c *Chat) check() error {
	end := c.runtime.Ended()
	if end != nil {
		return end
	}

	return nil
}
