// Package stickers turns images, GIFs and short videos into WebP stickers, and
// keeps the ones a community wants to use again.
//
// It needs ffmpeg. It draws new ones when typst and prlimit are there too.
package stickers

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/sticker"
	"github.com/risinghq/botkit/internal/typst"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	commandName = "sticker"
	libraryName = "stickers"
)

type stickers struct {
	maker   *sticker.Maker
	library library
	// drawer is nil on a machine without typst.
	drawer *typst.Runner
}

// New is a module.New. Without ffmpeg on PATH the module registers no commands.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	built := module.Module{
		Name: "stickers", About: "Turns pictures and short videos into stickers, and keeps those of each chat.",
	}

	maker, err := sticker.NewMaker(host.TTS)
	if errors.Is(err, media.ErrNoFFmpeg) {
		host.Log.InfoContext(ctx, "stickers disabled: ffmpeg not found on PATH")

		built.Needs = "ffmpeg on the server"

		return built, nil
	}

	if err != nil {
		return module.Module{}, err
	}

	kept, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &stickers{maker: maker, library: library{store: kept}}

	drawer, err := typst.New("typst", "", typst.DefaultLimits())

	switch {
	case errors.Is(err, exec.ErrNotFound):
		host.Log.InfoContext(ctx, "drawn stickers disabled", "error", err)
	case err != nil:
		return module.Module{}, fmt.Errorf("set up drawn stickers: %w", err)
	default:
		feature.drawer = drawer.WithSystemFonts()
	}

	built.Commands, built.Tools, built.Page = feature.commands(), feature.tools(), feature.library.page()
	built.OnMove, built.OnDelete = kept.move, kept.forget

	return built, nil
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

// making is the sticker to make, which is the attached picture unless it has a name.
type making struct {
	Name     string `about:"The name of a kept sticker to use as the picture, instead of an attached one"                                                              json:"name"           optional:"true"`
	Sound    string `about:"Only when someone asks for a sticker with sound: video for the sound of the attached video, audio for the attached voice message or audio" choices:"video,audio" json:"sound"    optional:"true"`
	Say      string `about:"Words that the sticker speaks, only when someone asks for a sticker that talks"                                                            json:"say"            optional:"true"`
	Language string `about:"The language of those words, as two letters such as es"                                                                                    json:"language"       optional:"true"`
}

type choice struct {
	Name string `about:"The name of the sticker, such as happy cat"`
}

func (s *stickers) tools() []module.Tool {
	tools := []module.Tool{{
		Name: "make_sticker",
		Description: "Turn the image, GIF or short video of this message, or of the one it replies to, into a sticker, " +
			"when someone asks for it. It can also give a sticker a sound. The chat sees the sticker, so do not describe it.",
		Place: module.InBoth,
		Run:   module.Takes(s.make),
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

	if s.drawer != nil {
		tools = append(tools, s.drawTool())
	}

	return tools
}

func (s *stickers) run(ctx context.Context, req module.Request) error {
	if strings.TrimSpace(req.Args) != "" {
		return s.sendKept(ctx, req, req.Args)
	}

	visual := sticker.AttachedTo(req.Message, sticker.IsVisual)
	if visual == nil {
		return messaging.Refuse("Attach or reply to an image, GIF or short video with `%ssticker`.", req.Prefix)
	}

	made, err := s.maker.Convert(ctx, req.Chat, visual)
	if err != nil {
		return err
	}

	return send(ctx, req, made)
}

func (s *stickers) make(ctx context.Context, req module.Request, asked making) (string, error) {
	made, err := s.pictured(ctx, req, asked.Name)
	if err != nil {
		return "", err
	}

	sound, err := s.soundFor(ctx, req, asked)
	if err != nil {
		return "", err
	}

	if sound != nil {
		made.Sound = sound
	}

	return sentAs(made), send(ctx, req, made)
}

// pictured is the kept sticker of that name, or else the attached picture as one.
func (s *stickers) pictured(ctx context.Context, req module.Request, name string) (messaging.Sticker, error) {
	if name != "" {
		return s.library.find(ctx, shelfOf(req.Message), name)
	}

	visual := sticker.AttachedTo(req.Message, isStickerOrVisual)
	if visual == nil {
		return messaging.Sticker{}, messaging.Refuse("There is no image, GIF or short video in the message or in the one it replies to.")
	}

	return s.maker.Convert(ctx, req.Chat, visual)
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

	source := sticker.AttachedTo(req.Message, isStickerOrVisual)
	if source == nil {
		return messaging.Refuse("Attach or reply to the sticker, image, GIF or short video to keep.")
	}

	made, err := s.maker.Convert(ctx, req.Chat, source)
	if err != nil {
		return err
	}

	return s.library.keep(ctx, req.Message, name, made)
}

func (s *stickers) sendKept(ctx context.Context, req module.Request, name string) error {
	found, err := s.library.find(ctx, shelfOf(req.Message), name)
	if err != nil {
		return err
	}

	return send(ctx, req, found)
}

func send(ctx context.Context, req module.Request, made messaging.Sticker) error {
	err := req.Chat.SendSticker(ctx, made)
	if err != nil {
		return fmt.Errorf("send sticker: %w", err)
	}

	return nil
}

func isStickerOrVisual(candidate *messaging.Media) bool {
	return candidate.Kind == messaging.MediaSticker || sticker.IsVisual(candidate)
}
