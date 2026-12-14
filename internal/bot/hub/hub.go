// Package hub joins several messaging services into one bot.Transport, so that
// a bot written once serves people on all of them.
package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/totallynotdavid/botkit/internal/bot"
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
	Transport bot.Transport
	// Owns reports whether an address belongs to the platform.
	Owns func(addr bot.Address) bool
}

// Hub is a bot.Transport over its links. It sends to the platform that owns the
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
	ended  *bot.SessionEndedError
}

var (
	_ bot.Transport      = (*Hub)(nil)
	_ bot.CommunityHost  = (*Hub)(nil)
	_ bot.CommandMenu    = (*Hub)(nil)
	_ bot.Broadcasts     = (*Hub)(nil)
	_ bot.Replier        = (*Hub)(nil)
	_ bot.Publisher      = (*Hub)(nil)
	_ bot.Stickers       = (*Hub)(nil)
	_ bot.StickerReplier = (*Hub)(nil)
	_ bot.AudioSender    = (*Hub)(nil)
	_ bot.AudioReplier   = (*Hub)(nil)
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
func (h *Hub) Connect(ctx context.Context, handle func(bot.Event)) error {
	err := h.start()
	if err != nil {
		return err
	}

	for _, each := range h.links {
		err = each.Transport.Connect(ctx, func(evt bot.Event) { h.receive(each, evt, handle) })

		end, ended := errors.AsType[*bot.SessionEndedError](err)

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

func (h *Hub) SendText(ctx context.Context, recipient bot.Address, text string) error {
	return h.through(recipient, func(to bot.Transport) error { return to.SendText(ctx, recipient, text) })
}

func (h *Hub) SendImage(ctx context.Context, recipient bot.Address, img bot.Image) error {
	return h.through(recipient, func(to bot.Transport) error { return to.SendImage(ctx, recipient, img) })
}

func (h *Hub) SendSticker(ctx context.Context, recipient bot.Address, sticker bot.Sticker) error {
	return h.through(recipient, func(to bot.Transport) error {
		return bot.ReplySticker(ctx, to, bot.Message{Chat: recipient}, sticker)
	})
}

func (h *Hub) ReplySticker(ctx context.Context, msg bot.Message, sticker bot.Sticker) error {
	return h.through(msg.Chat, func(to bot.Transport) error { return bot.ReplySticker(ctx, to, msg, sticker) })
}

func (h *Hub) SendAudio(ctx context.Context, recipient bot.Address, audio bot.Audio) error {
	return h.through(recipient, func(to bot.Transport) error {
		return bot.ReplyAudio(ctx, to, bot.Message{Chat: recipient}, audio)
	})
}

func (h *Hub) ReplyAudio(ctx context.Context, msg bot.Message, audio bot.Audio) error {
	return h.through(msg.Chat, func(to bot.Transport) error { return bot.ReplyAudio(ctx, to, msg, audio) })
}

func (h *Hub) Publish(ctx context.Context, recipient bot.Address, text string) error {
	return h.through(recipient, func(to bot.Transport) error { return bot.Publish(ctx, to, recipient, text) })
}

func (h *Hub) ReplyText(ctx context.Context, msg bot.Message, text string) error {
	return h.through(msg.Chat, func(to bot.Transport) error { return bot.ReplyText(ctx, to, msg, text) })
}

func (h *Hub) ReplyImage(ctx context.Context, msg bot.Message, img bot.Image) error {
	return h.through(msg.Chat, func(to bot.Transport) error { return bot.ReplyImage(ctx, to, msg, img) })
}

// OfferCommands gives the commands to each platform that has a menu for them.
func (h *Hub) OfferCommands(specs []bot.CommandSpec) {
	for _, each := range h.links {
		if menu, ok := each.Transport.(bot.CommandMenu); ok {
			menu.OfferCommands(specs)
		}
	}
}

func (h *Hub) React(ctx context.Context, msg bot.Message, emoji string) error {
	return h.through(msg.Chat, func(to bot.Transport) error { return to.React(ctx, msg, emoji) })
}

func (h *Hub) Download(ctx context.Context, media *bot.Media) ([]byte, error) {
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
func (h *Hub) CommunityOf(community bot.Address) (bot.Community, error) {
	owner, err := h.owner(community)
	if err != nil {
		return nil, err
	}

	in, ok := owner.Transport.(bot.Community)
	if !ok {
		return nil, fmt.Errorf("%s: %w", owner.Name, bot.ErrNoCommunity)
	}

	return in, nil
}

// FindBroadcast asks each platform that has feeds until one knows the link. A
// link names no platform, unlike an address.
func (h *Hub) FindBroadcast(ctx context.Context, ref string) (bot.Broadcast, error) {
	err := bot.ErrNoBroadcasts

	for _, each := range h.links {
		feeds, ok := each.Transport.(bot.Broadcasts)
		if !ok {
			continue
		}

		var found bot.Broadcast

		found, err = feeds.FindBroadcast(ctx, ref)
		if err == nil {
			return found, nil
		}

		err = fmt.Errorf("%s: %w", each.Name, err)
	}

	return bot.Broadcast{}, err
}

func (h *Hub) start() error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.running {
		return bot.ErrAlreadyConnected
	}

	h.running = true
	for _, each := range h.links {
		each.up, each.ended = false, nil
	}

	return nil
}

func (h *Hub) receive(from *link, evt bot.Event, handle func(bot.Event)) {
	h.mu.Lock()
	defer h.mu.Unlock()

	switch evt := evt.(type) {
	case bot.MessageReceived:
		evt.Message.Media = from.mark(evt.Message.Media)
		evt.Message.Quoted = from.mark(evt.Message.Quoted)

		handle(evt)
	case bot.Connected:
		h.log.Info("platform connected", slog.String("platform", from.Name))
		h.setUp(from, true, evt, handle)
	case bot.Disconnected:
		h.log.Warn("platform disconnected, waiting to reconnect", slog.String("platform", from.Name))
		h.setUp(from, false, evt, handle)
	case bot.SessionEnded:
		h.end(from, &bot.SessionEndedError{Reason: evt.Reason, Detail: evt.Detail, Remedy: evt.Remedy})

		if h.over() != nil {
			handle(evt)
		}
	default:
		handle(evt)
	}
}

// mark returns a copy of media that Download can trace back to l.
func (l *link) mark(media *bot.Media) *bot.Media {
	if media == nil {
		return nil
	}

	marked := *media
	marked.Raw = origin{link: l, raw: media.Raw}

	return &marked
}

// setUp records whether from is connected. The bot hears only about the first
// platform that comes up and the last one that drops. h.mu must be held.
func (h *Hub) setUp(from *link, up bool, evt bot.Event, handle func(bot.Event)) {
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
func (h *Hub) end(from *link, end *bot.SessionEndedError) {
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
func (h *Hub) over() *bot.SessionEndedError {
	var last *bot.SessionEndedError

	for _, each := range h.links {
		if each.ended == nil {
			return nil
		}

		last = each.ended
	}

	return last
}

func (h *Hub) owner(addr bot.Address) (*link, error) {
	for _, each := range h.links {
		if each.Owns(addr) {
			return each, nil
		}
	}

	return nil, fmt.Errorf("%w: %q", ErrUnownedAddress, addr)
}

// through runs call on the transport of the platform that owns addr.
func (h *Hub) through(addr bot.Address, call func(bot.Transport) error) error {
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
