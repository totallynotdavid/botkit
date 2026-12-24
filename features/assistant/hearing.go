package assistant

import (
	"context"
	"errors"
	"fmt"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// maxSpoken is how many characters of a voice message the model reads, which is
// about ten minutes of speech.
const maxSpoken = 10_000

// hearing writes down the voice messages that people ask about. Its speech is nil
// while the operator sets no server for it.
type hearing struct {
	speech module.Transcriber
}

// read returns what a message says. A recording becomes text, and any other
// attachment is returned as it is.
func (h hearing) read(ctx context.Context, chat *messaging.Chat, text string, media *messaging.Media) (string, *messaging.Media, error) {
	if h.speech == nil || media == nil || !media.IsAudio() {
		return text, media, nil
	}

	said, err := h.writeDown(ctx, chat, media)
	if err != nil {
		return "", nil, err
	}

	said = "(A voice message, written down by a program that can mistake a word:)\n" + said
	if text != "" {
		said += "\n\n" + text
	}

	return said, nil, nil
}

func (h hearing) writeDown(ctx context.Context, chat *messaging.Chat, recording *messaging.Media) (string, error) {
	stop := chat.ShowTyping(ctx)
	defer stop()

	data, err := chat.Download(ctx, recording)
	if err != nil {
		return "", fmt.Errorf("fetch the voice message: %w", err)
	}

	if len(data) > module.MaxRecordingMB<<20 {
		return "", messaging.Refuse("That audio is too long for me. I take up to %d MB.", module.MaxRecordingMB)
	}

	said, err := h.speech.Transcribe(ctx, data, recording.MIME)
	if err != nil {
		return "", errors.Join(
			fmt.Errorf("write down the voice message: %w", err),
			chat.Send(ctx, "I could not hear that voice message. Try again later, or write it."),
		)
	}

	if said == "" {
		return "", messaging.Refuse("I hear nobody speak there.")
	}

	if letters := []rune(said); len(letters) > maxSpoken {
		said = string(letters[:maxSpoken]) + "\n(The voice message goes on.)"
	}

	return said, nil
}
