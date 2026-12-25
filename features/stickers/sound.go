package stickers

import (
	"context"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/sticker"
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
		return s.maker.Speak(ctx, asked.Say, asked.Language, maxSpokenRunes)
	}

	switch asked.Sound {
	case fromVideo:
		return s.attachedSound(ctx, req, media.StickerSeconds, sticker.IsVideo)
	case fromAudio:
		return s.attachedSound(ctx, req, media.SoundSeconds, (*messaging.Media).IsAudio)
	default:
		return nil, nil //nolint:nilnil // A sticker is silent unless someone asks.
	}
}

func (s *stickers) attachedSound(
	ctx context.Context, req module.Request, seconds int, wanted func(*messaging.Media) bool,
) (*messaging.Audio, error) {
	source := sticker.AttachedTo(req.Message, wanted)
	if source == nil {
		return nil, messaging.Refuse("There is no such sound in the message or in the one it replies to.")
	}

	data, err := sticker.Download(ctx, req.Chat, source)
	if err != nil {
		return nil, err
	}

	return s.maker.Sound(ctx, data, seconds)
}

// sentAs is what the AI reads about a sticker it sent. No service reports whether
// a phone plays the sound.
func sentAs(made messaging.Sticker) string {
	if made.Sound == nil {
		return "Sent."
	}

	return "Sent with its sound. Only recent versions of WhatsApp play it. Elsewhere it is silent."
}
