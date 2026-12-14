// Package hub joins several messaging services into one messaging.Transport, so that
// a bot written once serves people on all of them.
package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/totallynotdavid/botkit/messaging"
)

// ErrUnownedAddress is returned for an address that belongs to no platform of
// the bot, such as one saved while another platform was enabled.
var ErrUnownedAddress = errors.New("no platform of this bot has the address")

// ErrForeignMedia is returned by Download for media the hub did not deliver.
var ErrForeignMedia = errors.New("media did not come from this hub")

// Link is one platform of the bot.
type Link struct {
	// Name is how the log names the platform.
	Name      string
	Transport messaging.Transport
	// Owns reports whether an address belongs to the platform.
	Owns func(addr messaging.Address) bool
}

// Hub is a messaging.Transport over its links. It sends to the platform that owns the
// recipient and reports the events of all of them, one at a time.
//
// A platform whose session ends stays out until the next Connect while the
// others go on. The bot's session ends when the last one does.
type Hub struct {
	log   *slog.Logger
	links []*link

	// mu also covers the handler, which expects one event at a time.
	mu      sync.Mutex
	running bool
}

type link struct {
	Link

	// dialed is set while the transport needs a Disconnect.
	dialed bool
	up     bool
	ended  *messaging.SessionEndedError
}

var (
	_ messaging.Transport      = (*Hub)(nil)
	_ messaging.CommunityHost  = (*Hub)(nil)
	_ messaging.CommandMenu    = (*Hub)(nil)
	_ messaging.Broadcasts     = (*Hub)(nil)
	_ messaging.Replier        = (*Hub)(nil)
	_ messaging.Publisher      = (*Hub)(nil)
	_ messaging.Stickers       = (*Hub)(nil)
	_ messaging.StickerReplier = (*Hub)(nil)
	_ messaging.AudioSender    = (*Hub)(nil)
	_ messaging.AudioReplier   = (*Hub)(nil)
)

// origin is the Raw value of the media the hub delivers.
type origin struct {
	link *link
	raw  any
}

func New(log *slog.Logger, links ...Link) *Hub {
	hub := &Hub{log: log}
	for _, each := range links {
		hub.links = append(hub.links, &link{Link: each})
	}

	return hub
}

// Connect connects every platform. One that has no session, such as an unpaired
// WhatsApp, is reported and left out. Any other failure fails them all, because
// the service manager retries it by starting the bot again.
func (h *Hub) Connect(ctx context.Context, handle func(messaging.Event)) error {
	err := h.start()
	if err != nil {
		return err
	}

	for _, each := range h.links {
		err = each.Transport.Connect(ctx, func(evt messaging.Event) { h.receive(each, evt, handle) })

		end, ended := errors.AsType[*messaging.SessionEndedError](err)

		switch {
		case ended:
			h.mu.Lock()
			h.end(each, end)
			h.mu.Unlock()
		case err != nil:
			h.Disconnect()

			return fmt.Errorf("connect to %s: %w", each.Name, err)
		default:
			each.dialed = true
		}
	}

	h.mu.Lock()
	end := h.over()
	h.mu.Unlock()

	if end != nil {
		h.Disconnect()

		return end
	}

	return nil
}

func (h *Hub) Disconnect() {
	for _, each := range h.links {
		if each.dialed {
			each.Transport.Disconnect()
			each.dialed = false
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.running = false
}

func (h *Hub) SendText(ctx context.Context, recipient messaging.Address, text string) error {
	return h.through(recipient, func(to messaging.Transport) error { return to.SendText(ctx, recipient, text) })
}

func (h *Hub) SendImage(ctx context.Context, recipient messaging.Address, img messaging.Image) error {
	return h.through(recipient, func(to messaging.Transport) error { return to.SendImage(ctx, recipient, img) })
}

func (h *Hub) SendSticker(ctx context.Context, recipient messaging.Address, sticker messaging.Sticker) error {
	return h.through(recipient, func(to messaging.Transport) error {
		return messaging.ReplySticker(ctx, to, messaging.Message{Chat: recipient}, sticker)
	})
}

func (h *Hub) ReplySticker(ctx context.Context, msg messaging.Message, sticker messaging.Sticker) error {
	return h.through(msg.Chat, func(to messaging.Transport) error { return messaging.ReplySticker(ctx, to, msg, sticker) })
}

func (h *Hub) SendAudio(ctx context.Context, recipient messaging.Address, audio messaging.Audio) error {
	return h.through(recipient, func(to messaging.Transport) error {
		return messaging.ReplyAudio(ctx, to, messaging.Message{Chat: recipient}, audio)
	})
}

func (h *Hub) ReplyAudio(ctx context.Context, msg messaging.Message, audio messaging.Audio) error {
	return h.through(msg.Chat, func(to messaging.Transport) error { return messaging.ReplyAudio(ctx, to, msg, audio) })
}

func (h *Hub) Publish(ctx context.Context, recipient messaging.Address, text string) error {
	return h.through(recipient, func(to messaging.Transport) error { return messaging.Publish(ctx, to, recipient, text) })
}

func (h *Hub) ReplyText(ctx context.Context, msg messaging.Message, text string) error {
	return h.through(msg.Chat, func(to messaging.Transport) error { return messaging.ReplyText(ctx, to, msg, text) })
}

func (h *Hub) ReplyImage(ctx context.Context, msg messaging.Message, img messaging.Image) error {
	return h.through(msg.Chat, func(to messaging.Transport) error { return messaging.ReplyImage(ctx, to, msg, img) })
}

// OfferCommands gives the commands to each platform that has a menu for them.
func (h *Hub) OfferCommands(specs []messaging.CommandSpec) {
	for _, each := range h.links {
		if menu, ok := each.Transport.(messaging.CommandMenu); ok {
			menu.OfferCommands(specs)
		}
	}
}

func (h *Hub) React(ctx context.Context, msg messaging.Message, emoji string) error {
	return h.through(msg.Chat, func(to messaging.Transport) error { return to.React(ctx, msg, emoji) })
}

func (h *Hub) Download(ctx context.Context, media *messaging.Media) ([]byte, error) {
	from, ok := media.Raw.(origin)
	if !ok {
		return nil, ErrForeignMedia
	}

	theirs := *media
	theirs.Raw = from.raw

	data, err := from.link.Transport.Download(ctx, &theirs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", from.link.Name, err)
	}

	return data, nil
}

// CommunityOf returns the platform of community, which manages it.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (h *Hub) CommunityOf(community messaging.Address) (messaging.Community, error) {
	owner, err := h.owner(community)
	if err != nil {
		return nil, err
	}

	in, ok := owner.Transport.(messaging.Community)
	if !ok {
		return nil, fmt.Errorf("%s: %w", owner.Name, messaging.ErrNoCommunity)
	}

	return in, nil
}

// FindBroadcast asks each platform that has feeds until one knows the link. A
// link names no platform, unlike an address.
func (h *Hub) FindBroadcast(ctx context.Context, ref string) (messaging.Broadcast, error) {
	err := messaging.ErrNoBroadcasts

	for _, each := range h.links {
		feeds, ok := each.Transport.(messaging.Broadcasts)
		if !ok {
			continue
		}

		var found messaging.Broadcast

		found, err = feeds.FindBroadcast(ctx, ref)
		if err == nil {
			return found, nil
		}

		err = fmt.Errorf("%s: %w", each.Name, err)
	}

	return messaging.Broadcast{}, err
}

func (h *Hub) start() error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.running {
		return messaging.ErrAlreadyConnected
	}

	h.running = true
	for _, each := range h.links {
		each.up, each.ended = false, nil
	}

	return nil
}

func (h *Hub) receive(from *link, evt messaging.Event, handle func(messaging.Event)) {
	h.mu.Lock()
	defer h.mu.Unlock()

	switch evt := evt.(type) {
	case messaging.MessageReceived:
		evt.Message.Media = from.mark(evt.Message.Media)
		evt.Message.Quoted = from.mark(evt.Message.Quoted)

		handle(evt)
	case messaging.Connected:
		h.log.Info("platform connected", slog.String("platform", from.Name))
		h.setUp(from, true, evt, handle)
	case messaging.Disconnected:
		h.log.Warn("platform disconnected, waiting to reconnect", slog.String("platform", from.Name))
		h.setUp(from, false, evt, handle)
	case messaging.SessionEnded:
		h.end(from, &messaging.SessionEndedError{Reason: evt.Reason, Detail: evt.Detail, Remedy: evt.Remedy})

		if h.over() != nil {
			handle(evt)
		}
	default:
		handle(evt)
	}
}

// mark returns a copy of media that Download can trace back to l.
func (l *link) mark(media *messaging.Media) *messaging.Media {
	if media == nil {
		return nil
	}

	marked := *media
	marked.Raw = origin{link: l, raw: media.Raw}

	return &marked
}

// setUp records whether from is connected. The bot hears only about the first
// platform that comes up and the last one that drops. h.mu must be held.
func (h *Hub) setUp(from *link, up bool, evt messaging.Event, handle func(messaging.Event)) {
	before := h.anyUp()
	from.up = up

	if h.anyUp() != before {
		handle(evt)
	}
}

func (h *Hub) anyUp() bool {
	for _, each := range h.links {
		if each.up {
			return true
		}
	}

	return false
}

// end leaves from out for the rest of the run. h.mu must be held.
func (h *Hub) end(from *link, end *messaging.SessionEndedError) {
	from.up, from.ended = false, end

	h.log.Error("platform is out until the operator acts",
		slog.String("platform", from.Name),
		slog.String("reason", end.Reason.String()),
		slog.String("detail", end.Detail),
		slog.String("remedy", end.Remedy),
	)
}

// over returns why the last platform ended, or nil while one has not. h.mu must
// be held.
func (h *Hub) over() *messaging.SessionEndedError {
	var last *messaging.SessionEndedError

	for _, each := range h.links {
		if each.ended == nil {
			return nil
		}

		last = each.ended
	}

	return last
}

func (h *Hub) owner(addr messaging.Address) (*link, error) {
	for _, each := range h.links {
		if each.Owns(addr) {
			return each, nil
		}
	}

	return nil, fmt.Errorf("%w: %q", ErrUnownedAddress, addr)
}

// through runs call on the transport of the platform that owns addr.
func (h *Hub) through(addr messaging.Address, call func(messaging.Transport) error) error {
	owner, err := h.owner(addr)
	if err != nil {
		return err
	}

	err = call(owner.Transport)
	if err != nil {
		return fmt.Errorf("%s: %w", owner.Name, err)
	}

	return nil
}
