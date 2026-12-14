package config

import (
	"errors"
	"net/url"
)

// Environment keys of a bot that transcribes audio.
const (
	KeyTranscribeURL   = "BOTKIT_TRANSCRIBE_URL"
	KeyTranscribeKey   = "BOTKIT_TRANSCRIBE_KEY"
	KeyTranscribeModel = "BOTKIT_TRANSCRIBE_MODEL"
)

// defaultModel is the name OpenAI gives its hosted Whisper. A server with a
// single model ignores it.
const defaultModel = "whisper-1"

// ErrNotHTTP is wrapped by errors for a URL that is not an http or https one.
var ErrNotHTTP = errors.New("not an http or https URL")

// Speech is the transcription server a bot sends audio to. The server speaks
// the OpenAI transcription API.
type Speech struct {
	// URL is the server's address up to the version, as in
	// "http://127.0.0.1:8080/v1". Empty turns transcription off.
	URL string
	// Key is the bearer token of a hosted server. Empty sends none.
	Key   string
	Model string
}

// Speech reads the transcription server's settings.
func (e *Env) Speech() Speech {
	cfg := Speech{
		URL:   e.String(KeyTranscribeURL, ""),
		Key:   e.String(KeyTranscribeKey, ""),
		Model: e.String(KeyTranscribeModel, defaultModel),
	}

	if cfg.URL == "" {
		return cfg
	}

	parsed, err := url.Parse(cfg.URL)

	switch {
	case err != nil:
		e.fail(KeyTranscribeURL, cfg.URL, err)
	case parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https":
		e.fail(KeyTranscribeURL, cfg.URL, ErrNotHTTP)
	}

	return cfg
}
