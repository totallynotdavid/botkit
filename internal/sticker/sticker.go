// Package sticker makes stickers from what people attach, and gives them sound. It
// refuses what cannot become one in words for the person who asked.
package sticker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/speech"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	megabyte = 1 << 20

	// MaxSource is the most bytes that a sticker is made from.
	MaxSource = 25 * megabyte
)

// ErrNoSound refuses a silent file as the sound of a sticker.
var ErrNoSound = messaging.Refuse("That has no sound.")

// Maker makes stickers with ffmpeg.
type Maker struct {
	converter *media.Converter
	// tts is nil in a bot that cannot speak.
	tts module.Synthesizer
}

// NewMaker returns media.ErrNoFFmpeg on a machine without ffmpeg.
func NewMaker(tts module.Synthesizer) (*Maker, error) {
	converter, err := media.New()
	if err != nil {
		return nil, fmt.Errorf("set up stickers: %w", err)
	}

	return &Maker{converter: converter, tts: tts}, nil
}

// Convert makes a sticker of source, which keeps the sound of a sticker that has one.
func (m *Maker) Convert(ctx context.Context, chat *messaging.Chat, source *messaging.Media) (messaging.Sticker, error) {
	data, err := Download(ctx, chat, source)
	if err != nil {
		return messaging.Sticker{}, err
	}

	made, err := m.Draw(ctx, data, source.MIME)
	if err != nil || source.Sound == nil {
		return made, err
	}

	sound, err := Download(ctx, chat, source.Sound)
	if err != nil {
		return messaging.Sticker{}, err
	}

	made.Sound, err = m.Sound(ctx, sound, media.ReceivedSoundSeconds)

	return made, err
}

// Draw makes a silent sticker of a picture, a GIF or a video.
func (m *Maker) Draw(ctx context.Context, data []byte, mime string) (messaging.Sticker, error) {
	made, err := m.converter.ToSticker(ctx, data, mime)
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

// Sound makes the sound of a sticker from the first seconds of a recording or a
// video.
func (m *Maker) Sound(ctx context.Context, data []byte, seconds int) (*messaging.Audio, error) {
	made, err := m.converter.ToStickerSound(ctx, data, seconds)
	if errors.Is(err, media.ErrNoSound) {
		return nil, ErrNoSound
	}

	if err != nil {
		return nil, fmt.Errorf("make the sound of a sticker: %w", err)
	}

	return &messaging.Audio{Data: made.Data, MIME: made.MIME, Seconds: made.Seconds}, nil
}

// Received is the sound of a sticker that someone sent, as it is.
func (m *Maker) Received(ctx context.Context, data []byte, mime string) (*messaging.Audio, error) {
	info, err := m.converter.Probe(ctx, data)
	if err != nil {
		return nil, fmt.Errorf("read the sound of a sticker: %w", err)
	}

	if info.AudioCodec == "" {
		return nil, ErrNoSound
	}

	return &messaging.Audio{Data: data, MIME: mime, Seconds: uint32(math.Ceil(info.Duration))}, nil
}

// Speak makes the sound of a sticker from a text of up to most characters.
func (m *Maker) Speak(ctx context.Context, text, language string, most int) (*messaging.Audio, error) {
	if m.tts == nil {
		return nil, messaging.Refuse("I can't speak here, so the sticker can't either.")
	}

	if utf8.RuneCountInString(text) > most {
		return nil, messaging.Refuse("A sticker says at most %d characters.", most)
	}

	voice, err := m.tts.Synthesize(ctx, module.Utterance{Text: text, Language: language})
	if errors.Is(err, speech.ErrLanguage) {
		return nil, messaging.Refuse("I can't speak that language.")
	}

	if err != nil {
		return nil, fmt.Errorf("speak for a sticker: %w", err)
	}

	return m.Sound(ctx, voice, media.SoundSeconds)
}

// Download fetches what a sticker or its sound is made from.
func Download(ctx context.Context, chat *messaging.Chat, source *messaging.Media) ([]byte, error) {
	data, err := chat.Download(ctx, source)
	if err != nil {
		return nil, fmt.Errorf("fetch media: %w", err)
	}

	if len(data) > MaxSource {
		return nil, messaging.Refuse("That file is too large for a sticker. Keep it under %d MB.", MaxSource/megabyte)
	}

	return data, nil
}

// AttachedTo returns the first attachment that is wanted, of msg or of the
// message it replies to.
func AttachedTo(msg messaging.Message, wanted func(*messaging.Media) bool) *messaging.Media {
	for _, candidate := range []*messaging.Media{msg.Media, msg.QuotedMedia()} {
		if candidate != nil && wanted(candidate) {
			return candidate
		}
	}

	return nil
}

// IsVisual reports whether candidate is a picture or a video, sent as one or as a
// file. A sticker is neither.
func IsVisual(candidate *messaging.Media) bool {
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

// IsVideo reports whether candidate is a video, sent as one or as a file.
func IsVideo(candidate *messaging.Media) bool {
	return candidate.Kind == messaging.MediaVideo || strings.HasPrefix(candidate.MIME, "video/")
}
