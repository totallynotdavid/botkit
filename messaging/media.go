package messaging

import (
	"context"
	"errors"
)

// ErrNoAudio is returned when a transport does not support sending audio.
var ErrNoAudio = errors.New("the transport cannot send audio")

// Stickers is an optional Transport interface for a service that sends WebP
// stickers natively, such as WhatsApp.
type Stickers interface {
	SendSticker(ctx context.Context, recipient Address, sticker Sticker) error
}

// StickerReplier is an optional Transport interface for replying to an
// interaction or message with a sticker.
type StickerReplier interface {
	ReplySticker(ctx context.Context, msg Message, sticker Sticker) error
}

// AudioSender is an optional Transport interface for sending audio files or
// voice notes.
type AudioSender interface {
	SendAudio(ctx context.Context, recipient Address, audio Audio) error
}

// AudioReplier is an optional Transport interface for replying to an
// interaction or message with audio.
type AudioReplier interface {
	ReplyAudio(ctx context.Context, msg Message, audio Audio) error
}

// ReplySticker answers msg with sticker, falling back to sending an image
// when the transport does not support native stickers.
func ReplySticker(ctx context.Context, client Transport, msg Message, sticker Sticker) error {
	service, err := ServiceFor(client, msg.Chat)
	if err != nil {
		return err
	}

	if replier, ok := service.(StickerReplier); ok {
		return replier.ReplySticker(ctx, msg, sticker) //nolint:wrapcheck // the caller names the operation.
	}

	if sender, ok := service.(Stickers); ok {
		return sender.SendSticker(ctx, msg.Chat, sticker) //nolint:wrapcheck // the caller names the operation.
	}

	return ReplyImage(ctx, service, msg, Image{Data: sticker.Data, MIME: "image/webp"})
}

// ReplyAudio answers msg with audio, returning ErrNoAudio when the transport
// does not support sending audio.
func ReplyAudio(ctx context.Context, client Transport, msg Message, audio Audio) error {
	service, err := ServiceFor(client, msg.Chat)
	if err != nil {
		return err
	}

	if replier, ok := service.(AudioReplier); ok {
		return replier.ReplyAudio(ctx, msg, audio) //nolint:wrapcheck // the caller names the operation.
	}

	if sender, ok := service.(AudioSender); ok {
		return sender.SendAudio(ctx, msg.Chat, audio) //nolint:wrapcheck // the caller names the operation.
	}

	return ErrNoAudio
}
