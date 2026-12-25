// Package drawing has a picture drawn by an image model.
package drawing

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

	"github.com/risinghq/botkit/messaging"
)

const (
	timeout     = 2 * time.Minute
	maxResponse = 32 << 20
	maxDetail   = 300
)

var errServer = errors.New("the image service failed")

// Client speaks the OpenAI images API.
type Client struct {
	address, key, model string
	http                *http.Client
}

// New returns nil without a key, for a bot that does not draw.
func New(key, address, model string) *Client {
	if key == "" {
		return nil
	}

	return &Client{
		address: strings.TrimRight(address, "/") + "/images/generations", key: key, model: model,
		http: &http.Client{Timeout: timeout},
	}
}

// Model is the name of the model that draws.
func (c *Client) Model() string { return c.model }

type order struct {
	Model      string `json:"model"`
	Prompt     string `json:"prompt"`
	Size       string `json:"size"`
	Quality    string `json:"quality"`
	Background string `json:"background"`
	Format     string `json:"output_format"` //nolint:tagliatelle // the name in the API.
}

type drawn struct {
	Data []struct {
		Picture []byte `json:"b64_json"` //nolint:tagliatelle // the name in the API.
	} `json:"data"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

// Draw returns a square PNG with a transparent background. It refuses what the
// service does not want to draw.
func (c *Client) Draw(ctx context.Context, prompt string) ([]byte, error) {
	payload, err := json.Marshal(order{
		Model: c.model, Prompt: prompt, Size: "1024x1024", Quality: "medium", Background: "transparent", Format: "png",
	})
	if err != nil {
		return nil, fmt.Errorf("encode a drawing request: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errServer, err)
	}

	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.key)

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errServer, err)
	}
	defer response.Body.Close() //nolint:errcheck // it is only read.

	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errServer, err)
	}

	return pictureIn(response, body)
}

func pictureIn(response *http.Response, body []byte) ([]byte, error) {
	var answer drawn

	err := json.Unmarshal(body, &answer)

	switch {
	case answer.Error.Code == "moderation_blocked":
		return nil, messaging.Refuse("The image service does not want to draw that.")
	case response.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: %s: %.*s", errServer, response.Status, maxDetail, body)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", errServer, err)
	case len(answer.Data) == 0 || len(answer.Data[0].Picture) == 0:
		return nil, fmt.Errorf("%w: it sent no picture", errServer)
	default:
		return answer.Data[0].Picture, nil
	}
}
