package yunta

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/drawing"
	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/internal/sticker"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	collectingFeature = "sticker collecting"
	sendingFeature    = "sticker sending"
	makingFeature     = "sticker making"
	drawingFeature    = "sticker drawing"
	soundFeature      = "sticker sound"
	namesFeature      = "sticker names"

	megabyte = 1 << 20
	// maxCollected and maxCollectedSound leave out what is no ordinary sticker.
	maxCollected      = 2 * megabyte
	maxCollectedSound = megabyte

	// listed is how many stickers the model can choose from.
	listed = 60

	lookAtStickers = 30 * time.Second
	looksAtOnce    = 10
	lookTokens     = 1000
	maxAbout       = 300

	lookRules = `You describe stickers of a chat, so that people find them later. Write two lines and nothing else.
The first line is a name of two to four words.
The second line is one sentence: who or what the sticker shows, the feeling or the reaction it stands for, and the words written on it, if any. The feeling matters most, because that is what people look for.`

	sendingGuide = `Stickers:
- A sticker says a joke, a greeting or a reaction better than a sentence, and often needs no words with it. Pick one from the list by its feeling.
- When none fits, send none.`
)

// stickers are what every chat shares: collected from what people send, and made for
// them.
type stickers struct {
	shelf    shelf
	switches *module.Switches
	usage    usage
	log      *slog.Logger
	// direct is whether the bot takes part in private chats.
	direct bool

	model     ai.Model
	modelName string
	files     openweb.Files
	// maker is nil on a machine without ffmpeg, and artist in a bot without a key
	// for an image model.
	maker  *sticker.Maker
	artist *drawing.Client
}

// equip finds what the bot makes stickers with.
func (s *stickers) equip(ctx context.Context, tts module.Synthesizer) error {
	maker, err := sticker.NewMaker(tts)
	if errors.Is(err, media.ErrNoFFmpeg) {
		s.log.InfoContext(ctx, "making stickers disabled: ffmpeg not found on PATH")

		return nil
	}

	s.maker = maker

	return err
}

// modules are the features that this bot can have on this machine.
func (s *stickers) modules() []module.Module {
	features := []module.Module{{
		Name: collectingFeature, About: "Keeps every sticker that people send, for all chats.",
		Overhear: s.collect, Page: s.page(),
	}, {
		Name: sendingFeature, About: "Sends a sticker that it keeps when one fits.",
		Guide: sendingGuide, Knows: s.known,
		Tools: []module.Tool{{
			Name: "send_sticker", Unasked: true,
			Description: "Send a sticker from the list. The chat sees it, so do not describe it.",
			Place:       module.InBoth, Run: module.Takes(s.send),
		}},
	}, {
		Name: namesFeature, About: "Gives a sticker another name when someone asks.",
		Tools: []module.Tool{{
			Name:        "name_sticker",
			Description: "Give a sticker from the list another name, only when someone asks for that.",
			Place:       module.InBoth, Run: module.Takes(s.rename),
		}},
	}}

	if s.maker == nil {
		return features
	}

	features = append(features, s.making(), s.sounding())

	if s.artist != nil {
		features = append(features, s.drawing())
	}

	return features
}

// collect keeps the sticker of a message. The model looks at it later, because the
// next message waits for this one.
func (s *stickers) collect(ctx context.Context, heard messaging.Overheard) error {
	if heard.Media == nil || heard.Media.Kind != messaging.MediaSticker || !heard.Group && !s.direct {
		return nil
	}

	data, err := heard.Download(ctx, heard.Media)
	if err != nil {
		return fmt.Errorf("fetch a sticker: %w", err)
	}

	if len(data) > maxCollected {
		return nil
	}

	seen, err := s.pictureOf(ctx, data)
	if err != nil || seen.Data == nil {
		return err
	}

	seen.Sound = s.soundWith(ctx, heard)
	_, err = s.shelf.add(ctx, kept{chat: heard.Chat, at: heard.Time}, seen)

	return err
}

// pictureOf is a sticker that someone sent, as it is where it can be. It is empty
// for the vector animations of Telegram, which ffmpeg does not read.
func (s *stickers) pictureOf(ctx context.Context, data []byte) (messaging.Sticker, error) {
	kind := http.DetectContentType(data)

	switch {
	case kind == media.StickerMIME:
		return messaging.Sticker{Data: data, Animated: bytes.Contains(data, []byte("ANIM"))}, nil
	case s.maker != nil && (strings.HasPrefix(kind, "image/") || strings.HasPrefix(kind, "video/")):
		return s.maker.Draw(ctx, data, kind)
	default:
		return messaging.Sticker{}, nil
	}
}

// soundWith is the sound of a sticker that someone sent. The sticker is worth
// keeping without it.
func (s *stickers) soundWith(ctx context.Context, heard messaging.Overheard) *messaging.Audio {
	source := heard.Media.Sound
	if source == nil || s.maker == nil || !s.switches.On(soundFeature) {
		return nil
	}

	data, err := heard.Download(ctx, source)
	if err != nil {
		s.log.WarnContext(ctx, "could not fetch the sound of a sticker", "error", err)

		return nil
	}

	if len(data) > maxCollectedSound {
		return nil
	}

	sound, err := s.maker.Received(ctx, data, source.MIME)
	if err != nil {
		s.log.WarnContext(ctx, "could not keep the sound of a sticker", "error", err)
	}

	return sound
}

// lookAtNew has the model name and describe the stickers that nobody did. One that
// fails does not hold up the others.
func (s *stickers) lookAtNew(ctx context.Context, _ messaging.Transport, now time.Time) error {
	unseen, err := s.shelf.unseen(ctx, now, looksAtOnce)
	if err != nil {
		return err
	}

	for _, id := range unseen {
		err := s.lookAt(ctx, id, now)
		if err != nil {
			s.log.WarnContext(ctx, "could not look at a sticker", "sticker", id, "error", err)
		}
	}

	return nil
}

func (s *stickers) lookAt(ctx context.Context, unseen int64, now time.Time) error {
	err := s.shelf.looking(ctx, unseen, now)
	if err != nil {
		return err
	}

	_, seen, err := s.shelf.take(ctx, unseen)
	if err != nil {
		return err
	}

	picture, err := ai.NewPicture(seen.Data)
	if err != nil {
		return fmt.Errorf("open a sticker: %w", err)
	}

	wrote := s.model.Write(ctx, ai.Order{Rules: lookRules, Text: "The sticker:", Picture: picture, MaxTokens: lookTokens})
	if wrote.Usage != (ai.Usage{}) {
		s.usage.count(ctx, &spent{Usage: wrote.Usage, kind: forLooking, model: s.modelName}, now)
	}

	if wrote.Err != nil {
		return fmt.Errorf("describe a sticker: %w", wrote.Err)
	}

	name, about, _ := strings.Cut(wrote.Text, "\n")
	if strings.TrimSpace(about) == "" {
		about = name
	}

	return s.shelf.describe(ctx, unseen, module.Preview(name), firstOf(about, maxAbout))
}

// firstOf is text on one line, with up to most characters.
func firstOf(text string, most int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))

	return string(runes[:min(len(runes), most)])
}

// known is the list that the model chooses from.
func (s *stickers) known(ctx context.Context, _ messaging.Address) (string, error) {
	newest, err := s.shelf.newest(ctx, listed)
	if err != nil {
		return "", err
	}

	if len(newest) == 0 {
		return "You keep no stickers yet.", nil
	}

	lines := []string{"The stickers you keep, the newest first:"}
	isLoud := s.switches.On(soundFeature)

	for index := range newest {
		one := &newest[index]
		line := "- [" + one.number() + "] " + one.title()

		if one.hasSound && isLoud {
			line += " (plays a sound)"
		}

		if one.about != "" {
			line += ": " + one.about
		}

		lines = append(lines, line)
	}

	return strings.Join(lines, "\n"), nil
}

type chosen struct {
	ID string `about:"The number of the sticker in the list, such as s7"`
}

func (s *stickers) send(ctx context.Context, req module.Request, asked chosen) (string, error) {
	id, err := numbered(asked.ID)
	if err != nil {
		return "", err
	}

	one, made, err := s.shelf.take(ctx, id)
	if err != nil {
		return "", err
	}

	if !s.switches.On(soundFeature) {
		made.Sound = nil
	}

	err = req.Chat.SendSticker(ctx, made)
	if err != nil {
		return "", err
	}

	return "Sent " + described(&one, made) + ".", nil
}

// described is how the model hears of a sticker that is in the chat now.
func described(one *kept, made messaging.Sticker) string {
	said := fmt.Sprintf("%q", one.title())
	if made.Sound != nil {
		said += " with its sound"
	}

	return said
}

type renamed struct {
	chosen

	Name string `about:"The new name, a few words"`
}

func (s *stickers) rename(ctx context.Context, _ module.Request, asked renamed) (string, error) {
	wanted, err := numbered(asked.ID)
	if err != nil {
		return "", err
	}

	name, err := s.nameTo(ctx, wanted, asked.Name)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("Renamed s%d to %q.", wanted, name), nil
}

func (s *stickers) nameTo(ctx context.Context, wanted int64, written string) (string, error) {
	name := module.Preview(written)
	if name == "" {
		return "", messaging.Refuse("Write a name.")
	}

	return name, s.shelf.rename(ctx, wanted, name)
}
