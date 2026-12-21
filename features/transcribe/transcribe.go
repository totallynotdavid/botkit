// Package transcribe is the module that writes down voice messages and calls. It
// hears one only when a person asks for it, and stores neither sound nor text.
//
// It has no command until the operator sets BOTKIT_TRANSCRIBE_URL.
package transcribe

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

const (
	megabyte = 1 << 20
	// maxAudio is the largest file OpenAI takes, in megabytes.
	maxAudio = 25
)

type transcribe struct {
	speech module.Transcriber
}

// New is a module.New. Without a transcription server the module has no
// commands, so nobody is offered one that cannot work.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	if host.Speech == nil {
		host.Log.InfoContext(ctx, "nothing is transcribed: no server is set",
			slog.String("setting", config.KeyTranscribeURL))

		return module.Module{}, nil
	}

	feature := &transcribe{speech: host.Speech}
	live := &calls{transcribe: feature, log: host.Log, prefix: host.Prefix, open: map[messaging.Address]*call{}}

	return module.Module{Commands: append([]module.Command{{
		Name:        "transcribe",
		Description: "Write down a voice message you reply to",
		Place:       module.InBoth,
		Usage:       "transcribe",
		Run:         feature.run,
	}}, live.commands()...)}, nil
}

func (t *transcribe) run(ctx context.Context, req module.Request) error {
	recording := audioOf(req.Message)
	if recording == nil {
		return messaging.Refuse("Reply to a voice message with `%stranscribe`.", req.Prefix)
	}

	data, err := req.Chat.Download(ctx, recording)
	if err != nil {
		return fmt.Errorf("fetch the audio: %w", err)
	}

	if len(data) > maxAudio*megabyte {
		return messaging.Refuse("That audio is too long for me. I take up to %d MB.", maxAudio)
	}

	text, err := t.speech.Transcribe(ctx, data, recording.MIME)
	if err != nil {
		return fmt.Errorf("transcribe: %w", err)
	}

	if text == "" {
		return messaging.Refuse("I hear nobody speak there.")
	}

	return req.Reply(ctx, "%s", text)
}

// audioOf returns the audio msg carries, or the one it replies to.
func audioOf(msg messaging.Message) *messaging.Media {
	for _, media := range []*messaging.Media{msg.Media, msg.QuotedMedia()} {
		if media != nil && (media.Kind == messaging.MediaAudio || strings.HasPrefix(media.MIME, "audio/")) {
			return media
		}
	}

	return nil
}
