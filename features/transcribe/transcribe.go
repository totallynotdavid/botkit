// Package transcribe is the module that writes down voice messages and calls. It
// hears one only when a person asks for it, and stores neither sound nor text.
//
// It has no command until the operator sets BOTKIT_TRANSCRIBE_URL.
package transcribe

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	moduleName = "transcribe"
	about      = "Writes down voice messages and calls."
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

		return module.Module{Name: moduleName, About: about, Needs: config.KeyTranscribeURL}, nil
	}

	feature := &transcribe{speech: host.Speech}
	live := &calls{transcribe: feature, log: host.Log, prefix: host.Prefix, open: map[messaging.Address]*call{}}

	return module.Module{Name: moduleName, About: about, Commands: append([]module.Command{{
		Name:        moduleName,
		Description: "Write down a voice message you reply to",
		Place:       module.InBoth,
		Usage:       moduleName,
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

	if len(data) > module.MaxRecordingMB<<20 {
		return messaging.Refuse("That audio is too long for me. I take up to %d MB.", module.MaxRecordingMB)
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
		if media != nil && media.IsAudio() {
			return media
		}
	}

	return nil
}
