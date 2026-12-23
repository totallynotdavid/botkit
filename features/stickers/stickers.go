// Package stickers turns images, GIFs and short videos into WebP stickers.
//
// It needs ffmpeg.
package stickers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	megabyte    = 1 << 20
	maxMediaMiB = 25
	commandName = "sticker"
)

type stickers struct {
	converter *media.Converter
}

// New is a module.New. Without ffmpeg on PATH the module registers no commands.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	converter, err := media.New()
	if errors.Is(err, media.ErrNoFFmpeg) {
		host.Log.InfoContext(ctx, "stickers disabled: ffmpeg not found on PATH")

		return module.Module{}, nil
	}

	if err != nil {
		return module.Module{}, fmt.Errorf("set up stickers: %w", err)
	}

	feature := &stickers{converter: converter}

	return module.Module{Commands: []module.Command{{
		Name:        commandName,
		Description: "Turn an image, GIF or short video into a sticker",
		Place:       module.InBoth,
		Usage:       commandName,
		Examples:    []string{commandName},
		Run:         feature.run,
	}}, Tools: []module.Tool{{
		Name: "make_sticker",
		Description: "Turn the image, GIF or short video of this message, or of the one it replies to, into a sticker, " +
			"when someone asks for it. The chat sees the sticker, so do not describe it.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, _ struct{}) (string, error) {
			visual := visualOf(req.Message)
			if visual == nil {
				return "", messaging.Refuse("There is no image, GIF or short video in the message or in the one it replies to.")
			}

			return "Sent.", feature.send(ctx, req, visual)
		}),
	}}}, nil
}

func (s *stickers) run(ctx context.Context, req module.Request) error {
	visual := visualOf(req.Message)
	if visual == nil {
		return messaging.Refuse("Attach or reply to an image, GIF or short video with `%ssticker`.", req.Prefix)
	}

	return s.send(ctx, req, visual)
}

// send answers with the sticker of visual.
func (s *stickers) send(ctx context.Context, req module.Request, visual *messaging.Media) error {
	data, err := req.Chat.Download(ctx, visual)
	if err != nil {
		return fmt.Errorf("fetch media: %w", err)
	}

	if len(data) > maxMediaMiB*megabyte {
		return messaging.Refuse("That file is too large for a sticker. Keep it under %d MB.", maxMediaMiB)
	}

	sticker, err := s.converter.ToSticker(ctx, data, visual.MIME)
	if errors.Is(err, media.ErrTooLarge) {
		return messaging.Refuse("Even after compressing, that clip is too large for a sticker. Try a shorter one.")
	}

	if errors.Is(err, media.ErrUnsupported) {
		return messaging.Refuse("I can only turn images, GIFs and short videos into stickers.")
	}

	if err != nil {
		return fmt.Errorf("make sticker: %w", err)
	}

	err = req.Chat.SendSticker(ctx, messaging.Sticker{Data: sticker.Data, Animated: sticker.Animated})
	if err != nil {
		return fmt.Errorf("send sticker: %w", err)
	}

	return nil
}

// visualOf returns the image, video, or image/video document on msg or its
// quoted reply.
func visualOf(msg messaging.Message) *messaging.Media {
	for _, candidate := range []*messaging.Media{msg.Media, msg.QuotedMedia()} {
		if isVisual(candidate) {
			return candidate
		}
	}

	return nil
}

func isVisual(candidate *messaging.Media) bool {
	if candidate == nil {
		return false
	}

	switch candidate.Kind {
	case messaging.MediaImage, messaging.MediaVideo:
		return true
	case messaging.MediaDocument:
		return strings.HasPrefix(candidate.MIME, "image/") || strings.HasPrefix(candidate.MIME, "video/")
	case messaging.MediaAudio, messaging.MediaSticker:
		return false
	default:
		return false
	}
}
