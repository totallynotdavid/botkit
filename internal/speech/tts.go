package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/config"
)

const (
	ttsTimeout    = 2 * time.Minute
	maxAudioBytes = 16 << 20
)

// ErrTTSServer is wrapped by errors for a failed text-to-speech request.
var ErrTTSServer = errors.New("the speech synthesis server failed")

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
}

// Synthesize turns text into audio bytes from the configured speech endpoint.
func (c *TTSClient) Synthesize(ctx context.Context, text string) ([]byte, error) {
	payload, err := json.Marshal(speechRequest{
		Model:          c.cfg.Model,
		Input:          text,
		Voice:          c.cfg.Voice,
		ResponseFormat: "opus",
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
