package speech

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/module"
)

const (
	ttsTimeout    = 2 * time.Minute
	maxAudioBytes = 64 << 20 // over ten minutes of WAV.
)

// ErrTTSServer is wrapped by errors for a failed text-to-speech request.
var ErrTTSServer = errors.New("the speech synthesis server failed")

// ErrLanguage is returned for a text in a language that the voice does not speak.
var ErrLanguage = errors.New("the voice does not speak this language")

// TTSClient synthesizes text into audio using an OpenAI-compatible speech API.
type TTSClient struct {
	cfg  config.TTS
	http *http.Client
}

// NewTTS returns nil when cfg has no server.
func NewTTS(cfg config.TTS) *TTSClient {
	if cfg.URL == "" {
		return nil
	}

	return &TTSClient{cfg: cfg, http: &http.Client{Timeout: ttsTimeout}}
}

type speechRequest struct {
	Model          string `json:"model"`
	Input          string `json:"input"`
	Voice          string `json:"voice"`
	ResponseFormat string `json:"response_format"` //nolint:tagliatelle // OpenAI speech API field name.
	Instructions   string `json:"instructions,omitempty"`
	// Language is not in the OpenAI API, whose server may refuse it.
	Language string `json:"language,omitempty"`
}

// Synthesize turns words into WAV audio from the configured speech endpoint.
func (c *TTSClient) Synthesize(ctx context.Context, words module.Utterance) ([]byte, error) {
	spoken, err := c.languageFor(words.Language)
	if err != nil {
		return nil, err
	}

	payload, err := json.Marshal(speechRequest{
		Model:          c.cfg.Model,
		Input:          words.Text,
		Voice:          cmp.Or(words.Voice, c.cfg.Voice),
		ResponseFormat: "wav", // More servers have it than opus.
		Instructions:   words.Manner,
		Language:       spoken,
	})
	if err != nil {
		return nil, fmt.Errorf("encode speech request: %w", err)
	}

	address := strings.TrimRight(c.cfg.URL, "/") + "/audio/speech"

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTTSServer, err)
	}

	request.Header.Set("Content-Type", "application/json")

	if c.cfg.Key != "" {
		request.Header.Set("Authorization", "Bearer "+c.cfg.Key)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTTSServer, err)
	}
	defer response.Body.Close() //nolint:errcheck // a body that was only read has nothing to lose.

	audio, err := io.ReadAll(io.LimitReader(response.Body, maxAudioBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTTSServer, err)
	}

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s: %.*s", ErrTTSServer, response.Status, maxDetail, audio)
	}

	if len(audio) == 0 {
		return nil, fmt.Errorf("%w: empty audio response", ErrTTSServer)
	}

	return audio, nil
}

// languageFor returns what the server calls the language of a code. An empty code
// is a text of unknown language.
func (c *TTSClient) languageFor(code string) (string, error) {
	if len(c.cfg.Languages) == 0 {
		return "", nil
	}

	if code == "" {
		return c.cfg.Languages[0].Name, nil
	}

	for _, language := range c.cfg.Languages {
		if strings.EqualFold(language.Code, code) {
			return language.Name, nil
		}
	}

	return "", ErrLanguage
}
