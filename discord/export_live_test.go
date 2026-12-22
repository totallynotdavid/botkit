//go:build live

package discord //nolint:testpackage // Sets the options of the client, like export_test.go.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"

	disgobot "github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/rest"
)

// HearBots makes the client take the accounts with these IDs for people. Discord
// lets no program join a call as a person.
func (c *Client) HearBots(ids ...string) {
	c.options = append(c.options, disgobot.WithRestClientConfigOpts(
		rest.WithHTTPClient(&http.Client{Transport: personified{ids: ids}}),
	))
}

// personified takes the bot mark off some members that Discord returns.
type personified struct{ ids []string }

func (p personified) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := http.DefaultTransport.RoundTrip(request)
	if err != nil || request.Method != http.MethodGet || !slices.Contains(p.ids, path.Base(request.URL.Path)) {
		return response, err //nolint:wrapcheck // The transport's own error.
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("read a member: %w", err)
	}

	err = response.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("close a member: %w", err)
	}

	body = bytes.ReplaceAll(body, []byte(`"bot":true`), []byte(`"bot":false`))
	response.Body = io.NopCloser(bytes.NewReader(body))
	response.ContentLength = int64(len(body))

	return response, nil
}
