package yunta

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/internal/sticker"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	maxSpoken = 200
	// maxDrawnName is how much of what was drawn names the drawing.
	maxDrawnName = 40

	drawingStyle = "\n\nDraw it as a sticker: one clear subject that fills the picture, bold outlines, flat and vivid shapes, " +
		"on a transparent background. No shadow, no border, and no words unless they were asked for."

	makingGuide = `Making stickers:
- When someone tags you on a picture, a GIF or a video and asks for nothing else, make a sticker of it.
- When they ask for a sticker of something that exists, search the web for a GIF or a picture of it, and then use sticker_from_link in the same answer. Do so for memes, characters and famous people too: a sticker of them is a link to a GIF that the web already shares, as in the GIF search of any chat app.
- The address of the file works, and so does that of a page about that one GIF or picture, such as one of Tenor, Giphy or Know Your Meme. A page of search results does not.
- When an address fails, try another one, up to four. Do not tell people about the ones that failed, and do not ask them which one to use.`

	soundGuide = `Stickers with sound:
- When someone wants a sticker with the sound of a real moment, first search for a direct address of a short mp4 or webm of it, which brings its own sound. Otherwise find a picture and a recording apart. The page of one sound on a site of sound effects, such as myinstants.com, works as its address. Have the sticker speak only when neither turns up, or when someone tells you the words.
- A recording that someone replies to can be the sound.
- Not every phone plays the sound. Never say that someone heard it.`

	drawingGuide = `Drawing stickers:
- Draw what does not exist. A drawing of a real person, character or meme is an invention, so look for a picture of those first.`
)

// voiced are the sounds that a new sticker can have, one at a time.
type voiced struct {
	Say       string `about:"Words that the sticker speaks, up to 200 characters"                                                    optional:"true"`
	Sound     string `about:"The address of a recording or a video whose sound the sticker plays, or of a page about that one alone" optional:"true"`
	Recording bool   `about:"Play the recording or video of this message or of the one it replies to, only when someone asks for it" optional:"true"`
}

// count is how many sounds were asked for.
func (v voiced) count() int {
	count := 0

	for _, isAsked := range []bool{v.Say != "", v.Sound != "", v.Recording} {
		if isAsked {
			count++
		}
	}

	return count
}

type attachedSticker struct {
	voiced

	Name string `about:"A name for it, only when someone asks for one" optional:"true"`
	Mute bool   `about:"Leave out the sound that a video has"          optional:"true"`
}

type linkedSticker struct {
	attachedSticker

	Address string `about:"The address of a picture, a GIF or a video, or of a page about that one alone"`
}

type drawnSticker struct {
	voiced

	Prompt string `about:"What to draw, in detail: the subject, its pose, its face and the colors"`
	Name   string `about:"A name for it, a few words"                                              optional:"true"`
}

type loudSticker struct {
	chosen
	voiced

	Name string `about:"A name for the new sticker, only when someone asks for one" optional:"true"`
}

func (s *stickers) making() module.Module {
	return module.Module{
		Name: makingFeature, About: "Makes stickers of pictures, GIFs and short videos, attached or from the web.",
		Guide: makingGuide,
		Tools: []module.Tool{{
			Name: "make_sticker",
			Description: "Make a sticker of the picture, GIF or video of this message, or of the one it replies to, and send it. " +
				"The chat sees it, so do not describe it.",
			Place: module.InBoth, Run: module.Takes(s.fromMessage),
		}, {
			Name: "sticker_from_link",
			Description: "Make a sticker of a picture, a GIF or a video on the web and send it. The chat sees it, so do not describe it. " +
				"It is for anything that someone wants a sticker of, characters of films and games, famous people and memes included: " +
				"search the web for one and pass its address.",
			Place: module.InBoth, Run: module.Takes(s.fromLink),
		}},
	}
}

func (s *stickers) sounding() module.Module {
	return module.Module{
		Name: soundFeature, About: "Gives stickers a sound, which recent versions of WhatsApp play.",
		Guide: soundGuide,
		Tools: []module.Tool{{
			Name: "sound_sticker",
			Description: "Make a new sticker with the picture of one from the list and a sound, and send it. " +
				"Give exactly one of say, sound and recording.",
			Place: module.InBoth, Run: module.Takes(s.withSound),
		}},
	}
}

func (s *stickers) drawing() module.Module {
	return module.Module{
		Name: drawingFeature, About: "Draws new stickers.",
		Guide: drawingGuide,
		Tools: []module.Tool{{
			Name:        "draw_sticker",
			Description: "Draw a new sticker and send it. The chat sees it, so do not describe it.",
			Place:       module.InBoth, Run: module.Takes(s.draw),
		}},
	}
}

func (s *stickers) fromMessage(ctx context.Context, req module.Request, asked attachedSticker) (string, error) {
	source := sticker.AttachedTo(req.Message, sticker.IsVisual)
	if source == nil {
		return "", messaging.Refuse("There is no picture, GIF or video in the message or in the one it replies to.")
	}

	data, err := sticker.Download(ctx, req.Chat, source)
	if err != nil {
		return "", err
	}

	return s.fromFile(ctx, req, asked, data, source.MIME)
}

func (s *stickers) fromLink(ctx context.Context, req module.Request, asked linkedSticker) (string, error) {
	file, err := s.files.Get(ctx, asked.Address, sticker.MaxSource, openweb.Video, openweb.Image)
	if err != nil {
		return "", err
	}

	return s.fromFile(ctx, req, asked.attachedSticker, file.Data, file.Type)
}

func (s *stickers) fromFile(
	ctx context.Context, req module.Request, asked attachedSticker, data []byte, kind string,
) (string, error) {
	made, err := s.maker.Draw(ctx, data, kind)
	if err != nil {
		return "", s.forgive(ctx, err, "That file does not open. Try another one.")
	}

	if asked.count() == 0 && !asked.Mute && strings.HasPrefix(kind, "video/") && s.switches.On(soundFeature) {
		made.Sound, err = s.maker.Sound(ctx, data, media.StickerSeconds)
		if err != nil && !errors.Is(err, sticker.ErrNoSound) {
			return "", s.forgive(ctx, err, "The sound of that video does not play. Mute it or try another one.")
		}
	}

	return s.publish(ctx, req, kept{name: module.Preview(asked.Name)}, made, asked.voiced)
}

func (s *stickers) draw(ctx context.Context, req module.Request, asked drawnSticker) (string, error) {
	err := module.CheckLength(asked.Prompt)
	if err != nil {
		return "", err
	}

	about := firstOf(asked.Prompt, maxAbout)
	if about == "" {
		return "", messaging.Refuse("Say what to draw.")
	}

	picture, err := s.artist.Draw(ctx, asked.Prompt+drawingStyle)
	if err != nil {
		return "", s.forgive(ctx, err, "The drawing did not work. Do not try it again now.")
	}

	s.usage.count(ctx, &spent{kind: forDrawing, model: s.artist.Model(), pictures: 1}, req.Message.Time)

	made, err := s.maker.Draw(ctx, picture, "image/png")
	if err != nil {
		return "", err
	}

	name := module.Preview(asked.Name)
	if name == "" {
		name = firstOf(asked.Prompt, maxDrawnName)
	}

	return s.publish(ctx, req, kept{name: name, about: about}, made, asked.voiced)
}

// withSound keeps the silent sticker beside the new one.
func (s *stickers) withSound(ctx context.Context, req module.Request, asked loudSticker) (string, error) {
	silent, err := numbered(asked.ID)
	if err != nil {
		return "", err
	}

	if asked.count() == 0 {
		return "", messaging.Refuse("Give one of say, sound and recording.")
	}

	one, made, err := s.shelf.take(ctx, silent)
	if err != nil {
		return "", err
	}

	if asked.Name != "" {
		one.name = module.Preview(asked.Name)
	}

	return s.publish(ctx, req, one, made, asked.voiced)
}

// publish gives made the sound that was asked for, keeps it, and sends it.
func (s *stickers) publish(
	ctx context.Context, req module.Request, one kept, made messaging.Sticker, asked voiced,
) (string, error) {
	isSilenced := asked.count() > 0 && !s.switches.On(soundFeature)

	if asked.count() > 0 && !isSilenced {
		sound, err := s.soundFor(ctx, req, asked)
		if err != nil {
			return "", err
		}

		made.Sound = sound
	}

	one.chat, one.at = req.Message.Chat, req.Message.Time

	saved, err := s.shelf.add(ctx, one, made)
	if err != nil {
		return "", err
	}

	err = req.Chat.SendSticker(ctx, made)
	if err != nil {
		return "", err
	}

	said := fmt.Sprintf("Made and sent %s. It is in the list as %s.", described(&saved, made), saved.number())
	if isSilenced {
		said += " It is silent, because your operator switched sounds off."
	}

	return said, nil
}

func (s *stickers) soundFor(ctx context.Context, req module.Request, asked voiced) (*messaging.Audio, error) {
	if asked.count() > 1 {
		return nil, messaging.Refuse("Give only one of say, sound and recording.")
	}

	switch {
	case asked.Say != "":
		return s.spoken(ctx, req, asked.Say)
	case asked.Sound != "":
		file, err := s.files.Get(ctx, asked.Sound, sticker.MaxSource, openweb.Audio, openweb.Video)
		if err != nil {
			return nil, err
		}

		return s.played(ctx, file.Data)
	default:
		source := sticker.AttachedTo(req.Message, func(one *messaging.Media) bool { return one.IsAudio() || sticker.IsVideo(one) })
		if source == nil {
			return nil, messaging.Refuse("There is no recording or video in the message or in the one it replies to.")
		}

		data, err := sticker.Download(ctx, req.Chat, source)
		if err != nil {
			return nil, err
		}

		return s.played(ctx, data)
	}
}

func (s *stickers) spoken(ctx context.Context, req module.Request, text string) (*messaging.Audio, error) {
	sound, err := s.maker.Speak(ctx, text, "", maxSpoken)
	if err != nil {
		return nil, s.forgive(ctx, err, "Speaking did not work. Do not try it again now.")
	}

	s.usage.count(ctx, &spent{
		kind: forSpeech, model: "text to speech", characters: int64(utf8.RuneCountInString(text)),
	}, req.Message.Time)

	return sound, nil
}

func (s *stickers) played(ctx context.Context, data []byte) (*messaging.Audio, error) {
	sound, err := s.maker.Sound(ctx, data, media.SoundSeconds)
	if err != nil {
		return nil, s.forgive(ctx, err, "That sound does not play. Try another one.")
	}

	return sound, nil
}

// forgive turns a failure of a file or of a service into words for the model, which
// can then do something else. An answer that ran out of time stays a failure.
func (s *stickers) forgive(ctx context.Context, err error, words string) error {
	if _, isRefusal := errors.AsType[*messaging.RefusalError](err); isRefusal || ctx.Err() != nil {
		return err
	}

	s.log.WarnContext(ctx, "could not make a sticker", "error", err)

	return messaging.Refuse("%s", words)
}
