// Package github talks to GitHub for the modules that read or change repositories.
// It says what went wrong in words for a chat, and leaves who may do what to them.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
)

const (
	timeout   = 15 * time.Second
	mostFound = 15
)

var (
	// ErrMissing is a refusal, so an AI can say it.
	ErrMissing = messaging.Refuse("GitHub has no such repository, or this account cannot see it.")

	errToken     = messaging.Refuse("GitHub does not accept the token any more. The operator has to connect the account again.")
	errBusy      = messaging.Refuse("GitHub takes no more questions for now. Try again in an hour.")
	errSlow      = messaging.Refuse("GitHub did not answer in time.")
	errNoIssues  = messaging.Refuse("That repository has its issues switched off.")
	errPlan      = messaging.Refuse("GitHub publishes websites from public repositories only, unless the account pays for more.")
	errForbidden = messaging.Refuse("The token of the bot may not do that there. A fine-grained token needs access to that very " +
		"repository, with write permission for this kind of change. A classic one needs the scope repo, or public_repo for " +
		"public repositories, and the account has to be able to push. A GitHub App needs that very permission, and has to be " +
		"installed on the repository.")
)

// Client acts as the account of its token, or as an App.
type Client struct {
	api rest.Client
	// app is nil for a token.
	app *App
}

// New returns a Client of the API at address. Without a token it sees what is
// public.
func New(address, token string) Client {
	header := http.Header{}
	header.Set("Accept", "application/vnd.github+json")
	header.Set("User-Agent", "botkit")
	header.Set("X-Github-Api-Version", "2022-11-28")

	if token != "" {
		header.Set("Authorization", "Bearer "+token)
	}

	return Client{api: rest.Client{HTTP: &http.Client{Timeout: timeout}, URL: address, Header: header}}
}

// ask reads the answer into the value that into points to, unless into is nil.
func (c Client) ask(ctx context.Context, method, path string, body, into any) error {
	if c.app != nil {
		token, err := c.app.token(ctx)
		if err != nil {
			return err
		}

		return New(c.app.address, token).ask(ctx, method, path, body, into)
	}

	answer, err := c.api.Send(ctx, method, path, body)
	if err != nil {
		return explain(method, err)
	}

	if into == nil {
		return nil
	}

	err = json.Unmarshal(answer.Body, into)
	if err != nil {
		return fmt.Errorf("read the answer of GitHub: %w", err)
	}

	return nil
}

func (c Client) get(ctx context.Context, path string, into any) error {
	return c.ask(ctx, http.MethodGet, path, nil, into)
}

// fetch is get for an answer that is wanted as it is.
func fetch[T any](ctx context.Context, client Client, path string) (T, error) { //nolint:ireturn // T is a struct or a list at every call.
	var found T

	err := client.get(ctx, path, &found)

	return found, err
}

// listing asks for one page of up to most, the last of order first.
func listing(order string, most int) url.Values {
	return url.Values{"sort": {order}, "per_page": {strconv.Itoa(min(most, MaxListed))}}
}

// explain turns what GitHub refuses into a refusal that helps.
func explain(method string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errSlow
	}

	refused, isRefusal := errors.AsType[*rest.StatusError](err)
	if !isRefusal || refused.Code >= http.StatusInternalServerError {
		return fmt.Errorf("ask GitHub: %w", err)
	}

	return refusal(method, refused)
}

func refusal(method string, refused *rest.StatusError) error {
	said := reasonOf(refused.Body)

	switch {
	case refused.Code == http.StatusUnauthorized:
		return errToken
	case refused.Code == http.StatusTooManyRequests, refused.Header.Get("X-Ratelimit-Remaining") == "0":
		return errBusy
	case refused.Code == http.StatusGone:
		return errNoIssues
	case strings.Contains(said, "plan does not support"):
		return errPlan
	case method == http.MethodGet:
		return unseen(refused.Code, said)
	case refused.Code == http.StatusForbidden, refused.Code == http.StatusNotFound:
		return errForbidden
	default:
		return messaging.Refuse("GitHub did not accept it: %s", said)
	}
}

// unseen explains why GitHub does not show something.
func unseen(code int, said string) error {
	switch code {
	// The search answers 422 for a repository that it cannot see.
	case http.StatusNotFound, http.StatusForbidden, http.StatusUnprocessableEntity:
		return ErrMissing
	default:
		return messaging.Refuse("GitHub did not show it: %s", said)
	}
}

// reasonOf reads why GitHub refused, which is in two places.
func reasonOf(body []byte) string {
	var told struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"`
	}

	err := json.Unmarshal(body, &told)
	if err != nil {
		return "it gave no reason."
	}

	reasons := []string{told.Message}

	for _, raw := range told.Errors {
		var detail struct {
			Message string `json:"message"`
		}

		// Some errors are only a text.
		err := json.Unmarshal(raw, &detail)
		if err == nil && detail.Message != "" {
			reasons = append(reasons, detail.Message)
		}
	}

	return strings.Join(reasons, ": ")
}

var repoName = regexp.MustCompile(`^(?:https?://)?(?:www\.)?(?:github\.com/)?([\w-]+)/([\w.-]+)(?:[/?#].*)?$`)

// NameOf reads the name of a repository, as owner/name, from that or from a link.
func NameOf(written string) (string, error) {
	found := repoName.FindStringSubmatch(strings.TrimSpace(written))
	if len(found) == 0 {
		return "", errName()
	}

	name := strings.TrimSuffix(found[2], ".git")
	if strings.Trim(name, ".") == "" {
		return "", errName()
	}

	return found[1] + "/" + name, nil
}

func errName() error { return messaging.Refuse("That is not a repository. Write it as owner/name.") }
