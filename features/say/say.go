// Package say turns text into voice messages using a configured speech
// synthesis server and ffmpeg.
//
// It has no command until the operator sets BOTKIT_TTS_URL.
package say

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/media"
	synthesis "github.com/risinghq/botkit/internal/speech"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	moduleName = "say"
	about      = "Speaks in voice messages."

	maxSpeechRunes = 500
)

type say struct {
	tts       module.Synthesizer
	converter *media.Converter
}

// New is a module.New. Without a TTS server the module has no commands.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	if host.TTS == nil {
		host.Log.InfoContext(ctx, "say disabled: no TTS server is set",
			slog.String("setting", config.KeyTTSURL))

		return module.Module{Name: moduleName, About: about, Needs: config.KeyTTSURL}, nil
	}

	converter, err := media.New()
	if err != nil {
		return module.Module{}, fmt.Errorf("set up say: %w", err)
	}

	feature := &say{tts: host.TTS, converter: converter}

	return module.Module{Name: moduleName, About: about, Commands: []module.Command{{
		Name:        moduleName,
		Description: "Turn text into a voice message",
		Place:       module.InBoth,
		Usage:       "say <text>",
		Examples:    []string{"say Good morning everyone"},
		Params:      []messaging.Param{{Name: "text", Description: "What to say", Required: true}},
		Run:         feature.run,
	}}, Tools: []module.Tool{{
		Name:    "send_voice_message",
		Unasked: true,
		Description: "Speak a text in a voice message, when someone asks you to say something aloud or to answer by voice. " +
			"The chat hears it, so do not repeat it in your answer.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked speech) (string, error) {
			return "Sent.", feature.speak(ctx, req, asked)
		}),
	}}}, nil
}

type speech struct {
	Text     string `about:"What to say, in up to 500 characters: plain words, without formatting, links or emoji"`
	Language string `about:"The language of the text, as two letters such as es"`
}

func (s *say) run(ctx context.Context, req module.Request) error {
	if strings.TrimSpace(req.Args) == "" {
		return req.Incomplete()
	}

	return s.speak(ctx, req, speech{Text: req.Args})
}

func (s *say) speak(ctx context.Context, req module.Request, asked speech) error {
	text := strings.TrimSpace(asked.Text)
	if text == "" {
		return messaging.Refuse("There is nothing to say.")
	}

	if utf8.RuneCountInString(text) > maxSpeechRunes {
		return messaging.Refuse("That text is too long to speak. Keep it under %d characters.", maxSpeechRunes)
	}

	rawAudio, err := s.tts.Synthesize(ctx, module.Utterance{Text: text, Language: asked.Language})
	if errors.Is(err, synthesis.ErrLanguage) {
		return messaging.Refuse("I can't speak that language.")
	}

	if err != nil {
		return fmt.Errorf("synthesize speech: %w", err)
	}

	opus, err := s.converter.ToOggOpus(ctx, rawAudio)
	if err != nil {
		return fmt.Errorf("encode voice note: %w", err)
	}

	err = req.Chat.SendAudio(ctx, messaging.Audio{
		Data:      opus.Data,
		MIME:      opus.MIME,
		Seconds:   opus.Seconds,
		VoiceNote: true,
	})
	if errors.Is(err, messaging.ErrNoAudio) {
		return messaging.Refuse("I can't send voice messages here.")
	}

	if err != nil {
		return fmt.Errorf("send voice message: %w", err)
	}

	return nil
}
