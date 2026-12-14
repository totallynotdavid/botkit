package cli_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

const (
	hookToken = "a-token-of-the-test"
	anyPort   = "127.0.0.1:0"
)

// hookBot answers requests with hooks and no message.
func hookBot(hooks ...module.Hook) cli.Command {
	cmd := runCommand(nil)
	cmd.HTTP = true
	cmd.Configure = func(*config.Env) cli.Build {
		return func(context.Context, *sql.DB, *auth.Service, *slog.Logger) (cli.Built, error) {
			return cli.Built{
				App:   runApp(func(context.Context, messaging.Message, *messaging.Chat) error { return nil }),
				Hooks: hooks,
			}, nil
		}
	}

	return cmd
}

// listening runs cmd and returns the URL it logs, with the result of the run.
func listening(ctx context.Context, t *testing.T, cmd cli.Command, client *fake.Client) (url string, done <-chan error) {
	t.Helper()

	logs, output := io.Pipe()
	log := slog.New(slog.NewJSONHandler(output, nil))
	ended := make(chan error, 1)

	go func() {
		err := cli.Run(ctx, cmd, runEnvironment(t, map[string]string{
			config.KeyHTTPAddr: anyPort, config.KeyHTTPToken: hookToken,
		}), log, using(client))

		ended <- errors.Join(err, output.Close())
	}()

	lines := json.NewDecoder(logs)

	for {
		var line struct {
			Address string `json:"address"`
		}

		err := lines.Decode(&line)
		if err != nil {
			t.Fatalf("the bot did not listen: %v", err)
		}

		if line.Address != "" {
			go func() {
				_, copyErr := io.Copy(io.Discard, logs)
				if copyErr != nil {
					t.Errorf("drain the logs: %v", copyErr)
				}
			}()

			return "http://" + line.Address, ended
		}
	}
}

func post(ctx context.Context, t *testing.T, url, authorization, body string) (status int, answer string) {
	t.Helper()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Authorization", authorization)

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := io.ReadAll(response.Body)

	err = errors.Join(err, response.Body.Close())
	if err != nil {
		t.Fatal(err)
	}

	return response.StatusCode, strings.TrimSpace(string(raw))
}

// say is a hook that sends the body to alice.
func say(request *http.Request, transport messaging.Transport) (module.Response, error) {
	text, err := io.ReadAll(request.Body)
	if err != nil {
		return module.Response{}, messaging.Refuse("too much")
	}

	if len(text) == 0 {
		return module.Response{}, messaging.Refuse("say what?")
	}

	err = transport.SendText(request.Context(), alice, string(text))
	if err != nil {
		return module.Response{}, fmt.Errorf("say: %w", err)
	}

	return module.Response{Status: http.StatusCreated, Body: len(text)}, nil
}

// saying runs a connected bot with the hook say and returns the hook's URL.
func saying(t *testing.T) (url string, client *fake.Client) {
	t.Helper()

	client = fake.New()
	url, _ = listening(t.Context(), t, hookBot(module.Hook{Pattern: "POST /say", Handle: say}), client)

	err := client.WaitConnected(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return url + "/say", client
}

func TestHooksAnswerOnlyRequestsWithTheToken(t *testing.T) {
	t.Parallel()

	url, client := saying(t)

	tests := []struct {
		name, authorization, body string
		status                    int
		answer                    string
	}{
		{"no token", "", "hi", http.StatusUnauthorized, `{"error":"The bearer token is missing or wrong."}`},
		{"another token", "Bearer " + hookToken + "x", "hi", http.StatusUnauthorized, `{"error":"The bearer token is missing or wrong."}`},
		{"the token", "Bearer " + hookToken, "hi", http.StatusCreated, "2"},
		{"a refusal", "Bearer " + hookToken, "", http.StatusUnprocessableEntity, `{"error":"say what?"}`},
		{"a huge body", "Bearer " + hookToken, strings.Repeat("a", 1<<20), http.StatusUnprocessableEntity, `{"error":"too much"}`},
	}

	for _, test := range tests {
		status, answer := post(t.Context(), t, url, test.authorization, test.body)
		if status != test.status || answer != test.answer {
			t.Errorf("%s: got %d %s, want %d %s", test.name, status, answer, test.status, test.answer)
		}
	}

	if sent := client.Sent(); len(sent) != 1 || sent[0].Text != "hi" {
		t.Errorf("sent = %+v, want only hi", sent)
	}
}

func TestAFailedHookKeepsTheCauseInTheLog(t *testing.T) {
	t.Parallel()

	url, client := saying(t)
	client.FailSends(errOpen)

	status, answer := post(t.Context(), t, url, "Bearer "+hookToken, "hi")
	if status != http.StatusBadGateway || strings.Contains(answer, errOpen.Error()) {
		t.Errorf("got %d %s, want 502 without the cause", status, answer)
	}

	client.FailSends(nil)

	status, _ = post(t.Context(), t, url, "Bearer "+hookToken, "hi")
	if status != http.StatusCreated {
		t.Errorf("the next request got %d, want 201", status)
	}
}

// A request in progress when the bot stops finishes before the app closes.
func TestRunFinishesARequestBeforeItStops(t *testing.T) {
	t.Parallel()

	entered, release := make(chan struct{}), make(chan struct{})
	slow := module.Hook{
		Pattern: "POST /slow",
		Handle: func(*http.Request, messaging.Transport) (module.Response, error) {
			close(entered)
			<-release

			return module.Response{Status: http.StatusOK, Body: "done"}, nil
		},
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	url, done := listening(ctx, t, hookBot(slow), fake.New())
	answered := make(chan string, 1)

	go func() {
		_, answer := post(context.WithoutCancel(ctx), t, url+"/slow", "Bearer "+hookToken, "")
		answered <- answer
	}()

	<-entered
	stop()

	select {
	case err := <-done:
		t.Fatalf("the bot stopped with a request in progress: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)

	if answer := <-answered; answer != `"done"` {
		t.Errorf("answer = %s, want done", answer)
	}

	err := stopped(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}
}

func TestRunRefusesToListenWithoutASafeToken(t *testing.T) {
	t.Parallel()

	const short = "hunter2"

	for _, token := range []string{"", short} {
		err := cli.Run(t.Context(), hookBot(), runEnvironment(t, map[string]string{
			config.KeyHTTPAddr: anyPort, config.KeyHTTPToken: token,
		}), slog.New(slog.DiscardHandler), using(fake.New()))
		if !errors.Is(err, config.ErrWeakToken) || strings.Contains(err.Error(), short) {
			t.Errorf("token %q: Run() = %v, want ErrWeakToken without the token", token, err)
		}
	}
}
