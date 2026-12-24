// Package stickers turns images, GIFs and short videos into WebP stickers, and
// keeps the ones a community wants to use again.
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
	libraryName = "stickers"
)

type stickers struct {
	converter *media.Converter
	library   library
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

	_, err = host.Database.ExecContext(ctx, librarySchema)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the table of stickers: %w", err)
	}

	feature := &stickers{converter: converter, library: library{database: host.Database}}

	return module.Module{
		Name:     "stickers",
		About:    "Turns pictures and short videos into stickers, and keeps those of each chat.",
		Commands: feature.commands(),
		Tools:    feature.tools(),
		Page:     feature.library.page(),
		OnMove:   moveLibrary,
		OnDelete: dropLibrary,
	}, nil
}

func (s *stickers) commands() []module.Command {
	return []module.Command{{
		Name:        commandName,
		Description: "Turn an image, GIF or short video into a sticker, or send a kept one",
		Place:       module.InBoth,
		Usage:       commandName + " [name]",
		Examples:    []string{commandName, commandName + " happy cat"},
		Run:         s.run,
	}, {
		Name:        libraryName,
		Description: "List the kept stickers, keep one or remove one",
		Place:       module.InBoth,
		Usage:       libraryName + " [keep <name> | remove <name>]",
		Examples:    []string{libraryName, libraryName + " keep happy cat", libraryName + " remove happy cat"},
		Run:         s.manage,
	}}
}

type choice struct {
	Name string `about:"The name of the sticker, such as happy cat"`
}

func (s *stickers) tools() []module.Tool {
	return []module.Tool{{
		Name: "make_sticker",
		Description: "Turn the image, GIF or short video of this message, or of the one it replies to, into a sticker, " +
			"when someone asks for it. The chat sees the sticker, so do not describe it.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, _ struct{}) (string, error) {
			visual := attachedTo(req.Message, isVisual)
			if visual == nil {
				return "", messaging.Refuse("There is no image, GIF or short video in the message or in the one it replies to.")
			}

			return "Sent.", s.sendMade(ctx, req, visual)
		}),
	}, {
		Name: "keep_sticker",
		Description: "Keep the sticker, image, GIF or short video of this message, or of the one it replies to, " +
			"under a name, so that this chat can ask for it later. Only when someone asks to keep it.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, chosen choice) (string, error) {
			return "Kept.", s.keep(ctx, req, chosen.Name)
		}),
	}, {
		Name:    "send_sticker",
		Unasked: true,
		Description: "Send a sticker that this chat kept, when someone asks for it by name. " +
			"A name that is not kept returns the names that are, which also answers which stickers there are. " +
			"The chat sees the sticker, so do not describe it.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, chosen choice) (string, error) {
			return "Sent.", s.sendKept(ctx, req, chosen.Name)
		}),
	}, {
		Name:        "remove_sticker",
		Description: "Remove a sticker that this chat kept, when someone asks for that.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, chosen choice) (string, error) {
			return "Removed.", s.library.remove(ctx, req, chosen.Name)
		}),
	}}
}

func (s *stickers) run(ctx context.Context, req module.Request) error {
	if strings.TrimSpace(req.Args) != "" {
		return s.sendKept(ctx, req, req.Args)
	}

	visual := attachedTo(req.Message, isVisual)
	if visual == nil {
		return messaging.Refuse("Attach or reply to an image, GIF or short video with `%ssticker`.", req.Prefix)
	}

	return s.sendMade(ctx, req, visual)
}

func (s *stickers) manage(ctx context.Context, req module.Request) error {
	action, name := module.CutWord(req.Args)

	switch strings.ToLower(action) {
	case "":
		return s.list(ctx, req)
	case "keep":
		return s.keep(ctx, req, name)
	case "remove":
		return s.library.remove(ctx, req, name)
	default:
		return req.Incomplete()
	}
}

func (s *stickers) list(ctx context.Context, req module.Request) error {
	names, err := s.library.names(ctx, shelfOf(req.Message))
	if err != nil {
		return err
	}

	if len(names) == 0 {
		return messaging.Refuse("No sticker is kept here yet. Reply to one with `%sstickers keep <name>`.", req.Prefix)
	}

	err = req.Chat.Send(ctx, "Stickers kept here: "+strings.Join(names, ", "))
	if err != nil {
		return fmt.Errorf("list the stickers: %w", err)
	}

	return nil
}

func (s *stickers) keep(ctx context.Context, req module.Request, name string) error {
	name, err := named(name)
	if err != nil {
		return err
	}

	source := attachedTo(req.Message, func(candidate *messaging.Media) bool {
		return candidate.Kind == messaging.MediaSticker || isVisual(candidate)
	})
	if source == nil {
		return messaging.Refuse("Attach or reply to the sticker, image, GIF or short video to keep.")
	}

	sticker, err := s.convert(ctx, req, source)
	if err != nil {
		return err
	}

	return s.library.keep(ctx, req.Message, name, sticker)
}

func (s *stickers) sendMade(ctx context.Context, req module.Request, visual *messaging.Media) error {
	sticker, err := s.convert(ctx, req, visual)
	if err != nil {
		return err
	}

	return send(ctx, req, sticker)
}

func (s *stickers) sendKept(ctx context.Context, req module.Request, name string) error {
	sticker, err := s.library.find(ctx, shelfOf(req.Message), name)
	if err != nil {
		return err
	}

	return send(ctx, req, sticker)
}

func send(ctx context.Context, req module.Request, sticker messaging.Sticker) error {
	err := req.Chat.SendSticker(ctx, sticker)
	if err != nil {
		return fmt.Errorf("send sticker: %w", err)
	}

	return nil
}

func (s *stickers) convert(ctx context.Context, req module.Request, source *messaging.Media) (messaging.Sticker, error) {
	data, err := req.Chat.Download(ctx, source)
	if err != nil {
		return messaging.Sticker{}, fmt.Errorf("fetch media: %w", err)
	}

	if len(data) > maxMediaMiB*megabyte {
		return messaging.Sticker{}, messaging.Refuse("That file is too large for a sticker. Keep it under %d MB.", maxMediaMiB)
	}

	made, err := s.converter.ToSticker(ctx, data, source.MIME)
	if errors.Is(err, media.ErrTooLarge) {
		return messaging.Sticker{}, messaging.Refuse("Even after compressing, that clip is too large for a sticker. Try a shorter one.")
	}

	if errors.Is(err, media.ErrUnsupported) {
		return messaging.Sticker{}, messaging.Refuse("I can only turn images, GIFs and short videos into stickers.")
	}

	if err != nil {
		return messaging.Sticker{}, fmt.Errorf("make sticker: %w", err)
	}

	return messaging.Sticker{Data: made.Data, Animated: made.Animated}, nil
}

// attachedTo returns the first attachment that is wanted, of msg or of the
// message it replies to.
func attachedTo(msg messaging.Message, wanted func(*messaging.Media) bool) *messaging.Media {
	for _, candidate := range []*messaging.Media{msg.Media, msg.QuotedMedia()} {
		if candidate != nil && wanted(candidate) {
			return candidate
		}
	}

	return nil
}

func isVisual(candidate *messaging.Media) bool {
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
