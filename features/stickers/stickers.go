// Package stickers turns images, GIFs and short videos into WebP stickers.
//
// It needs ffmpeg.
package stickers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/totallynotdavid/botkit/internal/media"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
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
	}}}, nil
}

func (s *stickers) run(ctx context.Context, req module.Request) error {
	visual := visualOf(req.Message)
	if visual == nil {
		return messaging.Refuse("Attach or reply to an image, GIF or short video with `%ssticker`.", req.Prefix)
	}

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
