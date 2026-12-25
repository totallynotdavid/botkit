// Package rest asks web services that speak JSON.
package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
)

const maxAnswer = 8 << 20

// Client asks one service. HTTP adds what the service needs to know who asks.
type Client struct {
	HTTP *http.Client
	// URL is what every path is added to.
	URL string
	// Header goes with every request.
	Header http.Header
}

// StatusError is an answer of the service that says no.
type StatusError struct {
	Code   int
	Header http.Header
	Body   []byte
}

func (e *StatusError) Error() string { return fmt.Sprintf("status %d: %s", e.Code, e.Body) }

// Answer is what the service says when it does not refuse.
type Answer struct {
	Header http.Header
	Body   []byte
}

// Ask sends body as JSON, unless it is nil, and reads the answer into the value
// that into points to.
func (c Client) Ask(ctx context.Context, method, path string, body, into any) error {
	answer, err := c.Send(ctx, method, path, body)
	if err != nil {
		return err
	}

	err = json.Unmarshal(answer.Body, into)
	if err != nil {
		return fmt.Errorf("understand the answer: %w", err)
	}

	return nil
}

// Send is Ask for an answer that is empty or not JSON, or whose header matters.
func (c Client) Send(ctx context.Context, method, path string, body any) (Answer, error) {
	sent, err := encode(body)
	if err != nil {
		return Answer{}, err
	}

	request, err := http.NewRequestWithContext(ctx, method, c.URL+path, sent)
	if err != nil {
		return Answer{}, fmt.Errorf("make the request: %w", err)
	}

	maps.Copy(request.Header, c.Header)

	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.HTTP.Do(request)
	if err != nil {
		return Answer{}, fmt.Errorf("send the request: %w", err)
	}
	defer response.Body.Close() //nolint:errcheck // it is only read.

	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return Answer{}, fmt.Errorf("read the answer: %w", err)
	}

	if response.StatusCode >= http.StatusMultipleChoices {
		return Answer{}, &StatusError{Code: response.StatusCode, Header: response.Header, Body: answer}
	}

	return Answer{Header: response.Header, Body: answer}, nil
}

func encode(body any) (io.Reader, error) {
	if body == nil {
		return http.NoBody, nil
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("write the request: %w", err)
	}

	return bytes.NewReader(encoded), nil
}
