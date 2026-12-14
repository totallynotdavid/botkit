// Package speech turns recorded speech into text with a server that speaks the
// OpenAI transcription API: a local whisper.cpp, or a hosted service.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/config"
)

const (
	// timeout bounds one transcription. A local server without a graphics card
	// needs minutes for a long recording.
	timeout = 5 * time.Minute

	// maxAnswer is far above the text of the longest recording a chat carries.
	maxAnswer = 4 << 20
	// maxDetail is how much of a server's error the log keeps.
	maxDetail = 300

	// silence is what whisper.cpp writes where nobody speaks.
	silence = "[BLANK_AUDIO]"
)

// ErrServer is wrapped by errors for an answer that is not a transcript.
var ErrServer = errors.New("the transcription server failed")

// Client sends audio to one server.
type Client struct {
	cfg  config.Speech
	http *http.Client
}

// New returns nil when cfg has no server.
func New(cfg config.Speech) *Client {
	if cfg.URL == "" {
		return nil
	}

	return &Client{cfg: cfg, http: &http.Client{Timeout: timeout}}
}

// Transcribe returns what is said in audio, which is "" when nobody speaks.
func (c *Client) Transcribe(ctx context.Context, audio []byte, mimeType string) (string, error) {
	body, contentType, err := c.form(audio, mimeType)
	if err != nil {
		return "", fmt.Errorf("write the form: %w", err)
	}

	address := strings.TrimRight(c.cfg.URL, "/") + "/audio/transcriptions"

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrServer, err)
	}

	request.Header.Set("Content-Type", contentType)

	if c.cfg.Key != "" {
		request.Header.Set("Authorization", "Bearer "+c.cfg.Key)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrServer, err)
	}
	defer response.Body.Close() //nolint:errcheck // a body that was only read has nothing to lose.

	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrServer, err)
	}

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: %s: %.*s", ErrServer, response.Status, maxDetail, answer)
	}

	// A pointer tells silence from an answer without a transcript. whisper.cpp
	// answers {"error": ...} with status 200 for audio it cannot read.
	var transcript struct {
		Text *string `json:"text"`
	}

	err = json.Unmarshal(answer, &transcript)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrServer, err)
	}

	if transcript.Text == nil {
		return "", fmt.Errorf("%w: no text in %.*s", ErrServer, maxDetail, answer)
	}

	// whisper.cpp breaks the line at every few seconds of speech, so in the middle
	// of sentences.
	words := strings.Fields(strings.ReplaceAll(*transcript.Text, silence, ""))

	return strings.Join(words, " "), nil
}

func (c *Client) form(audio []byte, mimeType string) (io.Reader, string, error) {
	var body bytes.Buffer

	form := multipart.NewWriter(&body)

	err := errors.Join(form.WriteField("model", c.cfg.Model), form.WriteField("response_format", "json"))
	if err != nil {
		return nil, "", err
	}

	file, err := form.CreateFormFile("file", fileName(mimeType))
	if err != nil {
		return nil, "", err //nolint:wrapcheck // Transcribe wraps it.
	}

	_, err = file.Write(audio)
	if err != nil {
		return nil, "", err //nolint:wrapcheck // Transcribe wraps it.
	}

	err = form.Close()
	if err != nil {
		return nil, "", err //nolint:wrapcheck // Transcribe wraps it.
	}

	return &body, form.FormDataContentType(), nil
}

// fileName names audio for OpenAI, which tells the format by the extension.
func fileName(mimeType string) string {
	kind, _, err := mime.ParseMediaType(mimeType)
	if err != nil {
		kind = ""
	}

	switch kind {
	case "audio/mpeg", "audio/mp3":
		return "audio.mp3"
	case "audio/mp4", "audio/x-m4a", "audio/m4a", "audio/aac":
		return "audio.m4a"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "audio.wav"
	case "audio/webm":
		return "audio.webm"
	case "audio/flac", "audio/x-flac":
		return "audio.flac"
	default:
		// Voice messages of WhatsApp and Discord are Ogg.
		return "audio.ogg"
	}
}
