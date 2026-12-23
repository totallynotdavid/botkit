package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const maxAnswer = 4 << 20

var (
	// errNotFound is a refusal, so the AI can say it.
	errNotFound = messaging.Refuse("GitHub has no such public repository.")
	errAnswer   = errors.New("GitHub refused")
)

type api struct {
	http  *http.Client
	url   string
	token string
	// own are the repositories that the operator named.
	own []string
}

type issue struct {
	Number   int       `json:"number"`
	Title    string    `json:"title"`
	Link     string    `json:"html_url"`
	Comments int       `json:"comments"`
	Updated  time.Time `json:"updated_at"`
}

func (a api) search(ctx context.Context, name, state, about string) (total int, issues []issue, err error) {
	// A colon would let the words ask for another repository.
	query := url.Values{"sort": {"updated"}, "per_page": {"15"}, "q": {
		"repo:" + name + " is:issue state:" + state + " " + strings.ReplaceAll(about, ":", " "),
	}}

	var found struct {
		Total int     `json:"total_count"`
		Items []issue `json:"items"`
	}

	err = a.get(ctx, name, "/search/issues?"+query.Encode(), &found)

	return found.Total, found.Items, err
}

func (a api) create(ctx context.Context, name, title, body string) (link string, err error) {
	sent, err := json.Marshal(map[string]string{"title": title, "body": body})
	if err != nil {
		return "", fmt.Errorf("write the issue: %w", err)
	}

	raw, err := a.ask(ctx, name, http.MethodPost, "/repos/"+name+"/issues", "application/vnd.github+json", sent)
	if err != nil {
		return "", err
	}

	var opened issue

	err = json.Unmarshal(raw, &opened)
	if err != nil {
		return "", fmt.Errorf("read the new issue: %w", err)
	}

	return opened.Link, nil
}

func (a api) readme(ctx context.Context, name string) (string, error) {
	raw, err := a.ask(ctx, name, http.MethodGet, "/repos/"+name+"/readme", "application/vnd.github.raw+json", nil)

	return string(raw), err
}

func (a api) get(ctx context.Context, name, path string, into any) error {
	raw, err := a.ask(ctx, name, http.MethodGet, path, "application/vnd.github+json", nil)
	if err != nil {
		return err
	}

	err = json.Unmarshal(raw, into)
	if err != nil {
		return fmt.Errorf("read the answer of GitHub: %w", err)
	}

	return nil
}

// ask sends a request about the repository called name.
func (a api) ask(ctx context.Context, name, method, path, accept string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.url+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("ask GitHub: %w", err)
	}

	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "botkit")

	// The token may open other private repositories, and anyone in a chat can ask.
	if a.token != "" && a.owns(name) {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}

	response, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask GitHub: %w", err)
	}
	defer response.Body.Close() //nolint:errcheck // it is only read.

	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return nil, fmt.Errorf("read the answer of GitHub: %w", err)
	}

	err = failure(response)
	if err != nil {
		return nil, err
	}

	return answer, nil
}

func failure(response *http.Response) error {
	code := response.StatusCode

	switch {
	case code < http.StatusMultipleChoices:
		return nil
	// The search answers 422 for a repository that it cannot see.
	case code == http.StatusNotFound, code == http.StatusUnprocessableEntity && response.Request.Method == http.MethodGet:
		return errNotFound
	case response.Header.Get("X-Ratelimit-Remaining") == "0":
		return messaging.Refuse("GitHub takes no more questions for now. Try again in an hour.")
	default:
		return fmt.Errorf("ask GitHub for %s: %w: %s", response.Request.URL.Path, errAnswer, response.Status)
	}
}
