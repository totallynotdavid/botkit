package messaging

import (
	"context"
	"errors"
)

// MaxFile is the size in bytes of the largest File that every service takes.
const MaxFile = 10 << 20

var (
	// ErrNoAudio is returned when a transport does not support sending audio.
	ErrNoAudio = errors.New("the transport cannot send audio")
	// ErrNoFiles is returned when a transport does not support sending files.
	ErrNoFiles = errors.New("the transport cannot send files")
)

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

// FileSender is an optional Transport interface for sending videos and documents.
type FileSender interface {
	SendFile(ctx context.Context, recipient Address, file File) error
}

// FileReplier is an optional Transport interface for replying to an
// interaction or message with a file.
type FileReplier interface {
	ReplyFile(ctx context.Context, msg Message, file File) error
}

// ReplyFile answers msg with file. It returns a *RefusalError for one larger than
// MaxFile, and ErrNoFiles when the transport does not support sending files.
func ReplyFile(ctx context.Context, client Transport, msg Message, file File) error {
	if len(file.Data) > MaxFile {
		return Refuse("The file is too large. It can have up to %d MB.", MaxFile>>20) //nolint:mnd // bytes in a MB.
	}

	service, err := ServiceFor(client, msg.Chat)
	if err != nil {
		return err
	}

	if replier, ok := service.(FileReplier); ok {
		return replier.ReplyFile(ctx, msg, file) //nolint:wrapcheck // the caller names the operation.
	}

	if sender, ok := service.(FileSender); ok {
		return sender.SendFile(ctx, msg.Chat, file) //nolint:wrapcheck // the caller names the operation.
	}

	return ErrNoFiles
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
