// Package fake is an in-memory messaging.Transport for tests. Tests deliver messages
// and session events by hand and read back what the bot sent; nothing reaches
// the network.
package fake

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// OwnAddress is the account a paired fake client is logged in as.
const OwnAddress messaging.Address = "51900000000@s.whatsapp.net"

// Tag is how a person mentions the bot. Deliver sets Message.Tag for a text that
// contains it.
const Tag = "@bot"

// Remedy is what the operator is told when a fake session ends.
const Remedy = "link the fake account again"

var (
	// ErrNotConnected is returned by sends outside Connect and Disconnect.
	ErrNotConnected = errors.New("fake: not connected")
	// ErrForeignMedia is returned by Download for media whose Raw is not the
	// []byte the fake expects.
	ErrForeignMedia = errors.New("fake: media Raw is not []byte")
	// ErrUnknownMessage is returned by EditText for a message the bot did not send.
	ErrUnknownMessage = errors.New("fake: no such message")
	// ErrInvalidSettle rejects a non-positive quiescence window.
	ErrInvalidSettle = errors.New("fake: settle window must be positive")
)

var (
	_ messaging.Transport   = (*Client)(nil)
	_ messaging.WorkTracker = (*Client)(nil)
	_ messaging.Stickers    = (*Client)(nil)
	_ messaging.AudioSender = (*Client)(nil)
	_ messaging.FileSender  = (*Client)(nil)
	_ messaging.Notifier    = (*Client)(nil)
	_ messaging.ReadMarker  = (*Client)(nil)
	_ messaging.DutyTaker   = (*Client)(nil)
	_ messaging.Identified  = (*Client)(nil)
)

// Sent is one message the bot sent. It has a text or exactly one of the fields
// after Notifies.
type Sent struct {
	To   messaging.Address
	Text string
	// Notifies is whom the text notifies without naming them, or empty.
	Notifies messaging.Address

	Image   *messaging.Image
	Sticker *messaging.Sticker
	Audio   *messaging.Audio
	File    *messaging.File
}

// Reaction is one reaction the bot set.
type Reaction struct {
	Chat      messaging.Address
	MessageID string
	Emoji     string
}

// Client records sends and reactions and delivers events to the handler
// passed to Connect. It is safe for concurrent use.
type Client struct {
	mu        sync.Mutex
	paired    bool
	stalled   bool
	onConnect []messaging.Event
	handle    func(messaging.Event)
	dialing   func(messaging.Event) // the handler of a stalled Connect, until it returns
	dialUp    chan struct{}         // closed once a Connect is stalled
	up        chan struct{}         // closed while connected
	sendErr   error
	duties    messaging.Duties
	// blocked are the users who take no direct message.
	blocked   map[messaging.Address]bool
	sent      []Sent
	texts     map[string]int             // the place in sent of each text, by message ID
	buttons   map[int][]messaging.Button // by the place in sent
	reactions []Reaction
	deleted   []string
	read      []string
	lastID    int
	now       func() time.Time
	activity  chan struct{}
	work      int
	workDone  chan struct{}
}

func New() *Client {
	return newClient(true)
}

// NewUnpaired returns a client whose store holds no device, so Connect fails
// with NotPaired.
func NewUnpaired() *Client {
	return newClient(false)
}

func (c *Client) TakeDuties(duties messaging.Duties) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.duties = duties
}

// Duties are those the bot asked permissions for.
func (c *Client) Duties() messaging.Duties {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.duties
}

func newClient(paired bool) *Client {
	return &Client{
		paired:   paired,
		now:      time.Now,
		texts:    make(map[string]int),
		blocked:  make(map[messaging.Address]bool),
		buttons:  make(map[int][]messaging.Button),
		up:       make(chan struct{}),
		dialUp:   make(chan struct{}),
		activity: make(chan struct{}),
		workDone: make(chan struct{}),
	}
}

// StallConnect makes Connect block until its context is done and then return
// the context's error, like a dial that hangs. Events emitted meanwhile reach
// the handler, as they do from a real client that is still dialing.
func (c *Client) StallConnect() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.stalled = true
}

// EmitOnConnect queues events that Connect emits after it has attached the
// handler and before it returns, like a connection that reports something
// during its handshake.
func (c *Client) EmitOnConnect(events ...messaging.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.onConnect = append(c.onConnect, events...)
}

// SetClock replaces the clock that dates delivered messages. Call it before the
// first one.
func (c *Client) SetClock(now func() time.Time) { c.now = now }

func (c *Client) Connect(ctx context.Context, handle func(messaging.Event)) error {
	stalled, queued, err := c.attach(handle)
	if err != nil {
		return err
	}

	if stalled {
		<-ctx.Done()

		c.mu.Lock()
		c.dialing = nil
		c.mu.Unlock()

		return fmt.Errorf("connect: %w", ctx.Err())
	}

	for _, evt := range queued {
		handle(evt)
	}

	return nil
}

func (c *Client) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.handle != nil {
		c.up = make(chan struct{})
	}

	c.handle = nil
}

// WaitConnected blocks until the client is connected or ctx is done. Tests
// call it after starting Run so events are not delivered before Connect.
func (c *Client) WaitConnected(ctx context.Context) error {
	c.mu.Lock()
	up := c.up
	c.mu.Unlock()

	select {
	case <-up:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for connection: %w", ctx.Err())
	}
}

// WaitDialing blocks until a stalled Connect is waiting or ctx is done.
func (c *Client) WaitDialing(ctx context.Context) error {
	select {
	case <-c.dialUp:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for dial: %w", ctx.Err())
	}
}

// Connected reports whether the client is between Connect and Disconnect.
func (c *Client) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.handle != nil
}

// Accounts returns the one that the client is logged in as.
func (c *Client) Accounts() []messaging.Account {
	return []messaging.Account{{Service: "WhatsApp", Name: "Kit", Handle: "+51900000000", Connected: c.Connected()}}
}

// Emit hands evt to the connected handler and returns once the handler does.
// Like a closed connection, a disconnected client drops it.
func (c *Client) Emit(evt messaging.Event) {
	c.mu.Lock()

	handle := c.handle
	if handle == nil {
		handle = c.dialing
	}

	c.mu.Unlock()

	if handle != nil {
		handle(evt)
	}
}

// Deliver emits msg as a received message and returns it as delivered. Empty
// fields are filled the way a direct message arrives: a generated ID, Chat
// and User equal to Sender, Account to User, and the current time. A text that
// contains Tag mentions the bot.
func (c *Client) Deliver(msg messaging.Message) messaging.Message {
	c.mu.Lock()
	if msg.ID == "" {
		msg.ID = c.nextID()
	}
	c.mu.Unlock()

	if msg.Chat == "" && !msg.Group {
		msg.Chat = msg.Sender
	}

	if msg.User == "" {
		msg.User = msg.Sender
	}

	if msg.Account == "" {
		msg.Account = string(msg.User)
	}

	if msg.Time.IsZero() {
		msg.Time = c.now()
	}

	if msg.Tag == "" && strings.Contains(msg.Text, Tag) {
		msg.Tag = Tag
	}

	c.Emit(messaging.MessageReceived{Message: msg})

	return msg
}

// EndSession emits a SessionEnded event with Remedy, as a service does when the
// account is unlinked, replaced or banned.
func (c *Client) EndSession(reason messaging.SessionEndReason, detail string) {
	c.Emit(messaging.SessionEnded{Reason: reason, Detail: detail, Remedy: Remedy})
}

// FailSends makes every later send and reaction return err, until it is
// called again with nil.
func (c *Client) FailSends(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sendErr = err
}

func (c *Client) SendText(
	_ context.Context, recipient messaging.Address, text string,
) (messaging.Sent, error) {
	return c.sendText(Sent{To: recipient, Text: text})
}

// NotifyText implements messaging.Notifier.
func (c *Client) NotifyText(_ context.Context, msg messaging.Message, text string) (messaging.Sent, error) {
	return c.sendText(Sent{To: msg.Chat, Text: text, Notifies: msg.Sender})
}

// MarkRead implements messaging.ReadMarker.
func (c *Client) MarkRead(_ context.Context, msg messaging.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.read = append(c.read, msg.ID)

	return nil
}

// Read returns the IDs of the messages the bot marked as read.
func (c *Client) Read() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return slices.Clone(c.read)
}

// EditText changes the text that Sent returns for sent, as its reader sees it.
func (c *Client) EditText(_ context.Context, sent messaging.Sent, text string) (messaging.Sent, error) {
	for _, message := range sent.IDs {
		known := false

		err := c.record(func() {
			var index int

			index, known = c.texts[message]
			if known {
				c.sent[index].Text = text
			}
		})
		if err != nil {
			return sent, err
		}

		if !known {
			return sent, fmt.Errorf("%w: %s", ErrUnknownMessage, message)
		}
	}

	return sent, nil
}

func (c *Client) SendImage(_ context.Context, recipient messaging.Address, img messaging.Image) error {
	return c.record(func() { c.sent = append(c.sent, Sent{To: recipient, Image: &img}) })
}

func (c *Client) SendSticker(_ context.Context, recipient messaging.Address, sticker messaging.Sticker) error {
	return c.record(func() { c.sent = append(c.sent, Sent{To: recipient, Sticker: &sticker}) })
}

func (c *Client) SendAudio(_ context.Context, recipient messaging.Address, audio messaging.Audio) error {
	return c.record(func() { c.sent = append(c.sent, Sent{To: recipient, Audio: &audio}) })
}

func (c *Client) SendFile(_ context.Context, recipient messaging.Address, file messaging.File) error {
	return c.record(func() { c.sent = append(c.sent, Sent{To: recipient, File: &file}) })
}

func (c *Client) React(_ context.Context, msg messaging.Message, emoji string) error {
	return c.record(func() {
		c.reactions = append(c.reactions, Reaction{Chat: msg.Chat, MessageID: msg.ID, Emoji: emoji})
	})
}

func (c *Client) DeleteMessage(_ context.Context, msg messaging.Message) error {
	return c.record(func() { c.deleted = append(c.deleted, msg.ID) })
}

// Download returns media.Raw, which tests set to the media's bytes.
func (c *Client) Download(_ context.Context, media *messaging.Media) ([]byte, error) {
	data, ok := media.Raw.([]byte)
	if !ok {
		return nil, ErrForeignMedia
	}

	return data, nil
}

func (c *Client) Sent() []Sent {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]Sent(nil), c.sent...)
}

// TextIDs are the message IDs of the texts in Sent, by their place there.
func (c *Client) TextIDs() map[int]string {
	c.mu.Lock()
	defer c.mu.Unlock()

	ids := make(map[int]string, len(c.texts))
	for id, place := range c.texts {
		ids[place] = id
	}

	return ids
}

func (c *Client) Reactions() []Reaction {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]Reaction(nil), c.reactions...)
}

// Buttons are those under the texts in Sent, by their place there.
func (c *Client) Buttons() map[int][]messaging.Button {
	c.mu.Lock()
	defer c.mu.Unlock()

	return maps.Clone(c.buttons)
}

// Deleted returns the IDs of the messages the bot deleted.
func (c *Client) Deleted() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]string(nil), c.deleted...)
}

func (c *Client) WaitForActivity(ctx context.Context, sent, reactions int) error {
	for {
		c.mu.Lock()
		if len(c.sent) > sent || len(c.reactions) > reactions {
			c.mu.Unlock()

			return nil
		}

		activity := c.activity
		c.mu.Unlock()

		select {
		case <-activity:
		case <-ctx.Done():
			return fmt.Errorf("wait for fake activity: %w", ctx.Err())
		}
	}
}

func (c *Client) BeginWork() {
	c.mu.Lock()
	c.work++
	c.mu.Unlock()
}

func (c *Client) EndWork() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.work == 0 {
		return
	}

	c.work--
	close(c.workDone)
	c.workDone = make(chan struct{})
}

// WaitForWork waits until all handlers currently running have returned. Callers
// must invoke it after Deliver so it observes that message's handlers.
func (c *Client) WaitForWork(ctx context.Context) error {
	for {
		c.mu.Lock()
		if c.work == 0 {
			c.mu.Unlock()

			return nil
		}

		done := c.workDone
		c.mu.Unlock()

		select {
		case <-done:
		case <-ctx.Done():
			return fmt.Errorf("wait for fake work: %w", ctx.Err())
		}
	}
}

// WaitForQuiescence waits for activity after the given counts and then for a
// settle window with no new sends or reactions. The window restarts whenever
// another reply is recorded, so callers observe a complete asynchronous turn.
func (c *Client) WaitForQuiescence(ctx context.Context, sent, reactions int, settle time.Duration) error {
	if settle <= 0 {
		return ErrInvalidSettle
	}

	err := c.WaitForActivity(ctx, sent, reactions)
	if err != nil {
		return err
	}

	for {
		c.mu.Lock()
		currentSent := len(c.sent)
		currentReactions := len(c.reactions)
		activity := c.activity
		c.mu.Unlock()

		timer := time.NewTimer(settle)
		select {
		case <-activity:
			if !timer.Stop() {
				<-timer.C
			}

			continue
		case <-timer.C:
			c.mu.Lock()
			unchanged := len(c.sent) == currentSent && len(c.reactions) == currentReactions
			c.mu.Unlock()

			if unchanged {
				return nil
			}
		}
	}
}

// BlockDirect makes user take no direct message from the bot.
func (c *Client) BlockDirect(user messaging.Address) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.blocked[user] = true
}

// nextID returns the ID of a new message. c.mu must be held.
func (c *Client) sendText(message Sent) (messaging.Sent, error) {
	sent := messaging.Sent{Chat: message.To}

	err := c.reachable(message.To)
	if err != nil {
		return sent, err
	}

	err = c.record(func() {
		id := c.nextID()
		c.texts[id] = len(c.sent)
		c.sent = append(c.sent, message)
		sent.IDs = []string{id}
	})

	return sent, err
}

func (c *Client) nextID() string {
	c.lastID++

	return "FAKE" + strconv.Itoa(c.lastID)
}

func (c *Client) record(add func()) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.handle == nil {
		return ErrNotConnected
	}

	if c.sendErr != nil {
		return c.sendErr
	}

	add()
	close(c.activity)
	c.activity = make(chan struct{})

	return nil
}

// attach connects the handler unless the client is stalled, which it reports
// so Connect can wait outside the lock. It also returns the events Connect
// emits once the lock is released.
func (c *Client) attach(handle func(messaging.Event)) (stalled bool, queued []messaging.Event, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.paired {
		return false, nil, &messaging.SessionEndedError{Reason: messaging.NotPaired, Remedy: Remedy}
	}

	if c.handle != nil {
		return false, nil, messaging.ErrAlreadyConnected
	}

	if c.stalled {
		c.dialing = handle

		select {
		case <-c.dialUp:
		default:
			close(c.dialUp)
		}

		return true, nil, nil
	}

	c.handle = handle
	close(c.up)

	return false, c.onConnect, nil
}

func (c *Client) reachable(recipient messaging.Address) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.blocked[recipient] {
		return messaging.Refuse("I can't write to you in private.")
	}

	return nil
}
