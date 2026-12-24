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
	"github.com/risinghq/botkit/internal/typst"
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
	// tts is nil in a bot that cannot speak.
	tts module.Synthesizer
	// drawer is nil on a machine without typst.
	drawer *typst.Runner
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

	shelves, err := openLibrary(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &stickers{converter: converter, library: shelves, tts: host.TTS}

	drawer, err := typst.New("typst", "", typst.DefaultLimits())

	switch {
	case errors.Is(err, exec.ErrNotFound):
		host.Log.InfoContext(ctx, "drawn stickers disabled", "error", err)
	case err != nil:
		return module.Module{}, fmt.Errorf("set up drawn stickers: %w", err)
	default:
		feature.drawer = drawer.WithSystemFonts()
	}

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

	visual := attachedTo(req.Message, isVisual)
	if visual == nil {
		return messaging.Refuse("Attach or reply to an image, GIF or short video with `%ssticker`.", req.Prefix)
	}

	sticker, err := s.convert(ctx, req, visual)
	if err != nil {
		return err
	}

	return send(ctx, req, sticker)
}

func (s *stickers) make(ctx context.Context, req module.Request, asked making) (string, error) {
	sticker, err := s.pictured(ctx, req, asked.Name)
	if err != nil {
		return "", err
	}

	sound, err := s.soundFor(ctx, req, asked)
	if err != nil {
		return "", err
	}

	if sound != nil {
		sticker.Sound = sound
	}

	return sentAs(sticker), send(ctx, req, sticker)
}

// pictured is the kept sticker of that name, or else the attached picture as one.
func (s *stickers) pictured(ctx context.Context, req module.Request, name string) (messaging.Sticker, error) {
	if name != "" {
		return s.library.find(ctx, shelfOf(req.Message), name)
	}

	visual := attachedTo(req.Message, isStickerOrVisual)
	if visual == nil {
		return messaging.Sticker{}, messaging.Refuse("There is no image, GIF or short video in the message or in the one it replies to.")
	}

	return s.convert(ctx, req, visual)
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

	source := attachedTo(req.Message, isStickerOrVisual)
	if source == nil {
		return messaging.Refuse("Attach or reply to the sticker, image, GIF or short video to keep.")
	}

	sticker, err := s.convert(ctx, req, source)
	if err != nil {
		return err
	}

	return s.library.keep(ctx, req.Message, name, sticker)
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

// convert makes a sticker of source, which keeps the sound of a sticker that has one.
func (s *stickers) convert(ctx context.Context, req module.Request, source *messaging.Media) (messaging.Sticker, error) {
	data, err := download(ctx, req, source)
	if err != nil {
		return messaging.Sticker{}, err
	}

	sticker, err := s.encode(ctx, data, source.MIME)
	if err != nil || source.Sound == nil {
		return sticker, err
	}

	sound, err := download(ctx, req, source.Sound)
	if err != nil {
		return messaging.Sticker{}, err
	}

	sticker.Sound, err = s.encodeSound(ctx, sound, media.ReceivedSoundSeconds)

	return sticker, err
}

func download(ctx context.Context, req module.Request, source *messaging.Media) ([]byte, error) {
	data, err := req.Chat.Download(ctx, source)
	if err != nil {
		return nil, fmt.Errorf("fetch media: %w", err)
	}

	if len(data) > maxMediaMiB*megabyte {
		return nil, messaging.Refuse("That file is too large for a sticker. Keep it under %d MB.", maxMediaMiB)
	}

	return data, nil
}

func (s *stickers) encode(ctx context.Context, data []byte, mime string) (messaging.Sticker, error) {
	made, err := s.converter.ToSticker(ctx, data, mime)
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

func isStickerOrVisual(candidate *messaging.Media) bool {
	return candidate.Kind == messaging.MediaSticker || isVisual(candidate)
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
