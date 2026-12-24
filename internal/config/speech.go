package config

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Environment keys of a bot that transcribes or synthesizes speech.
const (
	KeyTranscribeURL   = "BOTKIT_TRANSCRIBE_URL"
	KeyTranscribeKey   = "BOTKIT_TRANSCRIBE_KEY"
	KeyTranscribeModel = "BOTKIT_TRANSCRIBE_MODEL"

	KeyTTSURL   = "BOTKIT_TTS_URL"
	KeyTTSKey   = "BOTKIT_TTS_KEY"
	KeyTTSModel = "BOTKIT_TTS_MODEL"
	KeyTTSVoice = "BOTKIT_TTS_VOICE"

	KeyTTSLanguages = "BOTKIT_TTS_LANGUAGES"
)

const (
	// defaultModel is the name OpenAI gives its hosted Whisper. A server with a
	// single model ignores it.
	defaultModel = "whisper-1"

	defaultTTSModel = "tts-1"
	defaultTTSVoice = "alloy"
)

// ErrNotLanguage is wrapped by errors for a language that is not two or three letters.
var ErrNotLanguage = errors.New("not a language code such as en, or en=en_us")

var languageCode = regexp.MustCompile(`^[a-z]{2,3}$`)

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

// TTS is the speech synthesis server a bot sends text to. The server speaks
// the OpenAI audio speech API.
type TTS struct {
	URL   string
	Key   string
	Model string
	Voice string
	// Languages are those the voice speaks, the one to use for a text of unknown
	// language first. Empty leaves the language to the server.
	Languages []Language
}

// Language is one that a speech synthesis server has to be told about.
type Language struct {
	// Code is two or three letters, such as "en".
	Code string
	// Name is what the server calls it, such as "en_us".
	Name string
}

// Speech reads the transcription server's settings.
func (e *Env) Speech() Speech {
	cfg := Speech{
		URL:   e.String(KeyTranscribeURL, ""),
		Key:   e.String(KeyTranscribeKey, ""),
		Model: e.String(KeyTranscribeModel, defaultModel),
	}

	e.checkHTTPURL(KeyTranscribeURL, cfg.URL)

	return cfg
}

// TTS reads the speech synthesis server's settings.
func (e *Env) TTS() TTS {
	cfg := TTS{
		URL:   e.String(KeyTTSURL, ""),
		Key:   e.String(KeyTTSKey, ""),
		Model: e.String(KeyTTSModel, defaultTTSModel),
		Voice: e.String(KeyTTSVoice, defaultTTSVoice),

		Languages: e.languages(KeyTTSLanguages),
	}

	e.checkHTTPURL(KeyTTSURL, cfg.URL)

	return cfg
}

// languages reads comma-separated codes, each with the name the server gives it
// after an equals sign when that is another one.
func (e *Env) languages(key string) []Language {
	raw := e.String(key, "")
	if raw == "" {
		return nil
	}

	var languages []Language

	for part := range strings.SplitSeq(raw, ",") {
		code, name, renamed := strings.Cut(strings.TrimSpace(part), "=")
		if !renamed {
			name = code
		}

		if !languageCode.MatchString(code) || name == "" {
			e.fail(key, raw, ErrNotLanguage)

			return nil
		}

		languages = append(languages, Language{Code: code, Name: name})
	}

	return languages
}

func (e *Env) checkHTTPURL(key, rawURL string) {
	if rawURL == "" {
		return
	}

	parsed, err := url.Parse(rawURL)

	switch {
	case err != nil:
		e.fail(key, rawURL, err)
	case parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https":
		e.fail(key, rawURL, ErrNotHTTP)
	}
}
