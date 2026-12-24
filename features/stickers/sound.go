package stickers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/speech"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// maxSpokenRunes take about as long to say as a sound may last.
	maxSpokenRunes = 120

	fromVideo = "video"
	fromAudio = "audio"
)

// soundFor is the sound that someone asked for, or nil.
func (s *stickers) soundFor(ctx context.Context, req module.Request, asked making) (*messaging.Audio, error) {
	if asked.Say != "" {
		return s.spoken(ctx, asked.Say, asked.Language)
	}

	switch asked.Sound {
	case fromVideo:
		return s.attachedSound(ctx, req, media.StickerSeconds, func(candidate *messaging.Media) bool {
			return candidate.Kind == messaging.MediaVideo || strings.HasPrefix(candidate.MIME, "video/")
		})
	case fromAudio:
		return s.attachedSound(ctx, req, media.SoundSeconds, func(candidate *messaging.Media) bool {
			return candidate.Kind == messaging.MediaAudio || strings.HasPrefix(candidate.MIME, "audio/")
		})
	default:
		return nil, nil //nolint:nilnil // A sticker is silent unless someone asks.
	}
}

func (s *stickers) attachedSound(
	ctx context.Context, req module.Request, seconds int, wanted func(*messaging.Media) bool,
) (*messaging.Audio, error) {
	source := attachedTo(req.Message, wanted)
	if source == nil {
		return nil, messaging.Refuse("There is no such sound in the message or in the one it replies to.")
	}

	data, err := download(ctx, req, source)
	if err != nil {
		return nil, err
	}

	return s.encodeSound(ctx, data, seconds)
}

func (s *stickers) spoken(ctx context.Context, text, language string) (*messaging.Audio, error) {
	if s.tts == nil {
		return nil, messaging.Refuse("I can't speak here, so the sticker can't either.")
	}

	if utf8.RuneCountInString(text) > maxSpokenRunes {
		return nil, messaging.Refuse("A sticker says at most %d characters.", maxSpokenRunes)
	}

	voice, err := s.tts.Synthesize(ctx, text, language)
	if errors.Is(err, speech.ErrLanguage) {
		return nil, messaging.Refuse("I can't speak that language.")
	}

	if err != nil {
		return nil, fmt.Errorf("speak for a sticker: %w", err)
	}

	return s.encodeSound(ctx, voice, media.SoundSeconds)
}

func (s *stickers) encodeSound(ctx context.Context, data []byte, seconds int) (*messaging.Audio, error) {
	made, err := s.converter.ToStickerSound(ctx, data, seconds)
	if errors.Is(err, media.ErrNoSound) {
		return nil, messaging.Refuse("That has no sound.")
	}

	if err != nil {
		return nil, fmt.Errorf("make the sound of a sticker: %w", err)
	}

	return &messaging.Audio{Data: made.Data, MIME: made.MIME, Seconds: made.Seconds}, nil
}

// sentAs is what the AI reads about a sticker it sent. No service reports whether
// a phone plays the sound.
func sentAs(sticker messaging.Sticker) string {
	if sticker.Sound == nil {
		return "Sent."
	}

	return "Sent with its sound. Only recent versions of WhatsApp play it. Elsewhere it is silent."
}
