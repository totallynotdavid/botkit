package cli_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/internal/cli"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	sitePassword = "a-password-of-the-test"

	// dashboard is in the page of the dashboard app.
	dashboard = "<script"
)

type noteForm struct {
	Text string `about:"In a few words" label:"Note"`
	Size string `choices:"small,big"    label:"Size"`
}

// notes is a module with a page: a list of notes, which the operator adds and
// deletes.
func notes() module.Module {
	kept := map[string]string{"1": "Buy bread"}

	add := func(_ context.Context, _ module.Visit, _ string, form noteForm) (string, error) {
		if form.Text == "secret" {
			return "", errors.New("the disk at /private is full") //nolint:err113 // any error that is no refusal.
		}

		kept["2"] = form.Text

		return "Added.", nil
	}

	drop := func(_ context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
		delete(kept, row)

		return "", nil
	}

	return module.Module{
		Name: "notes", About: "Keeps notes.",
		Glance: func(context.Context, module.Visit) ([]module.Figure, error) {
			return []module.Figure{{Label: "Notes", Value: strconv.Itoa(len(kept))}}, nil
		},
		Parts: []module.Module{
			{Name: "paper", About: "Prints them.", Needs: "a printer"},
			{Name: "ink", About: "Is there.", Fixed: true},
		},
		Page: []module.Section{{
			Title: "All notes",
			Read: func(context.Context, module.Visit) (module.Content, error) {
				content := module.Content{Columns: []string{"Note", "Since"}}
				for id, text := range kept {
					content.Rows = append(content.Rows, module.Row{
						ID: id, Cells: []any{text, time.Date(2026, time.May, 4, 10, 0, 0, 0, time.UTC)},
					})
				}

				return content, nil
			},
			Picture: func(_ context.Context, row string) (messaging.Image, error) {
				return messaging.Image{Data: []byte("picture " + row), MIME: map[string]string{"1": "image/png", "2": "image/svg+xml"}[row]}, nil
			},
			Actions:    []module.Action{{Label: "Add", Run: module.Submits(add)}},
			RowActions: []module.Action{{Label: "Delete", Run: module.Submits(drop)}},
		}},
		Hooks: []module.Hook{{Pattern: "POST /notes", Handle: func(*http.Request, messaging.Transport) (module.Response, error) {
			return module.Response{Status: http.StatusOK, Body: "noted"}, nil
		}}},
	}
}

// visitor is a browser on the website.
type visitor struct {
	t      *testing.T
	url    string
	client http.Client
}

func (v *visitor) ask(method, path, body string, headers ...string) (status int, answer string) {
	v.t.Helper()

	request, err := http.NewRequestWithContext(v.t.Context(), method, v.url+path, strings.NewReader(body))
	if err != nil {
		v.t.Fatal(err)
	}

	for index := 0; index < len(headers); index += 2 {
		request.Header.Set(headers[index], headers[index+1])
	}

	response, err := v.client.Do(request)
	if err != nil {
		v.t.Fatal(err)
	}

	raw, err := io.ReadAll(response.Body)

	err = errors.Join(err, response.Body.Close())
	if err != nil {
		v.t.Fatal(err)
	}

	return response.StatusCode, strings.TrimSpace(string(raw))
}

func siteBot() cli.Command {
	cmd := runCommand(nil)
	cmd.HTTP, cmd.Site = true, true
	cmd.Configure = serving(notes())

	return cmd
}

func TestAnyoneSeesTheFrontPage(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	written := 0
	bot := notes()
	bot.Front = &module.Front{
		Write: func(context.Context) ([]byte, error) {
			written++

			return []byte("<h1>Hello</h1>"), nil
		},
		Files: fstest.MapFS{"font.woff2": {Data: []byte("letters")}},
	}

	cmd := siteBot()
	cmd.Configure = serving(bot)
	url, done := listening(ctx, t, cmd, fake.New())
	stranger := &visitor{t: t, url: url}

	for _, step := range []struct {
		path string
		want string
	}{
		{"/", "<h1>Hello</h1>"},
		{"/", "<h1>Hello</h1>"},
		{"/front/font.woff2", "letters"},
		{"/dashboard", dashboard},
	} {
		status, answer := stranger.ask(http.MethodGet, step.path, "")
		if status != http.StatusOK || !strings.Contains(answer, step.want) {
			t.Errorf("GET %s: %d %.200s, want %q", step.path, status, answer, step.want)
		}
	}

	cancel()

	err := stopped(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}

	if written != 1 {
		t.Errorf("the page was written %d times for two visits, want once", written)
	}
}

func TestTheWebsiteLetsOnlyItsOperatorSeeAndChangeTheBot(t *testing.T) {
	t.Parallel()

	// The race detector makes the key of a password take seconds.
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	url, done := listening(ctx, t, siteBot(), fake.New())

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}

	browser := &visitor{t: t, url: url, client: http.Client{Jar: jar}}

	const (
		app     = "/notes"
		bot     = "/site/bot"
		home    = "/site/overview"
		session = "/site/session"

		page   = "/site/pages/notes"
		add    = page + "/All%20notes/Add"
		remove = page + "/All%20notes/Delete"
		asJSON = `{"password":"` + sitePassword + `"}`
		off    = `{"on":false}`
	)

	steps := []struct {
		name, method, path, body string
		headers                  []string
		status                   int
		has, lacks               string
	}{
		{name: "a stranger gets the app", method: http.MethodGet, path: app, status: http.StatusOK, has: dashboard},
		{name: "also at the address itself", method: http.MethodGet, path: "/", status: http.StatusOK, has: dashboard},
		{name: "but no list", method: http.MethodGet, path: bot, status: http.StatusUnauthorized, lacks: "notes"},
		{name: "no overview", method: http.MethodGet, path: home, status: http.StatusUnauthorized, lacks: "Kit"},
		{name: "no page", method: http.MethodGet, path: page, status: http.StatusUnauthorized, lacks: "bread"},
		{name: "and no action", method: http.MethodPost, path: remove, body: `{"row":"1","input":{}}`, status: http.StatusUnauthorized},
		{
			name: "a made-up session is none", method: http.MethodGet, path: bot,
			headers: []string{"Cookie", "botkit_site=99999999999.x.x"}, status: http.StatusUnauthorized,
		},
		{name: "a wrong password", method: http.MethodPost, path: session, body: `{"password":"guess"}`, status: http.StatusUnauthorized},
		{name: "the password", method: http.MethodPost, path: session, body: asJSON, status: http.StatusOK},

		{
			name: "the list", method: http.MethodGet, path: bot, status: http.StatusOK,
			has: `{"name":"notes","about":"Keeps notes.","on":true,"page":true}`,
		},
		{
			name: "what cannot run and what always does", method: http.MethodGet, path: bot, status: http.StatusOK,
			has: `{"name":"paper","about":"Prints them.","of":"notes","needs":"a printer","on":false,"page":false},` +
				`{"name":"ink","about":"Is there.","of":"notes","fixed":true,"on":true,"page":false}`,
		},
		{
			name: "neither has a switch", method: http.MethodPut, path: "/site/features/paper", body: `{"on":true}`,
			status: http.StatusUnprocessableEntity, has: "needs a printer",
		},
		{
			name: "nor the other", method: http.MethodPut, path: "/site/features/ink", body: off,
			status: http.StatusUnprocessableEntity, has: "always on",
		},
		{
			name: "the overview", method: http.MethodGet, path: home, status: http.StatusOK,
			has: `{"accounts":[{"service":"WhatsApp","name":"Kit","handle":"+51900000000","connected":true}],` +
				`"glances":[{"feature":"notes","figures":[{"label":"Notes","value":"1"}],"page":true}]}`,
		},
		{name: "the page", method: http.MethodGet, path: page, status: http.StatusOK, has: `"cells":["Buy bread",{"at":"2026-05-04T10:00:00Z"}]`},
		{
			name: "its form", method: http.MethodGet, path: page, status: http.StatusOK,
			has: `[{"name":"text","label":"Note","hint":"In a few words","kind":"text"},` +
				`{"name":"size","label":"Size","kind":"choice","choices":["small","big"]}]`,
		},
		{name: "a picture", method: http.MethodGet, path: "/site/pictures/notes/All%20notes?row=1", status: http.StatusOK, has: "picture 1"},
		{name: "none that can hold a script", method: http.MethodGet, path: "/site/pictures/notes/All%20notes?row=2", status: http.StatusNotFound},

		{name: "an empty input", method: http.MethodPost, path: add, body: `{"input":{"text":" ","size":"big"}}`, status: http.StatusUnprocessableEntity, has: "Note is empty."},
		{name: "a choice that is none", method: http.MethodPost, path: add, body: `{"input":{"text":"a","size":"huge"}}`, status: http.StatusUnprocessableEntity, has: "small"},
		{
			name: "a failure keeps its cause in the log", method: http.MethodPost, path: add,
			body: `{"input":{"text":"secret","size":"big"}}`, status: http.StatusInternalServerError, lacks: "private",
		},
		{
			name: "another website cannot act", method: http.MethodPost, path: add, body: `{"input":{"text":"spam","size":"big"}}`,
			headers: []string{"Sec-Fetch-Site", "cross-site"}, status: http.StatusForbidden,
		},
		{name: "a filled form", method: http.MethodPost, path: add, body: `{"input":{"text":"Call Ana","size":"big"}}`, status: http.StatusOK, has: "Added."},
		{name: "an action on a row", method: http.MethodPost, path: remove, body: `{"row":"1","input":{}}`, status: http.StatusOK, has: "Done."},
		{name: "both show", method: http.MethodGet, path: page, status: http.StatusOK, has: "Call Ana", lacks: "Buy bread"},
		{name: "an unknown action", method: http.MethodPost, path: page + "/All%20notes/Burn", body: `{"input":{}}`, status: http.StatusNotFound},

		{name: "a session opens no hook", method: http.MethodPost, path: app, status: http.StatusUnauthorized},
		{name: "its token does", method: http.MethodPost, path: app, headers: []string{"Authorization", "Bearer " + hookToken}, status: http.StatusOK, has: "noted"},
		{name: "switch it off", method: http.MethodPut, path: "/site/features/notes", body: off, status: http.StatusOK, has: `"on":false`},
		{name: "the hook is gone", method: http.MethodPost, path: app, headers: []string{"Authorization", "Bearer " + hookToken}, status: http.StatusNotFound},
		{name: "and its figures", method: http.MethodGet, path: home, status: http.StatusOK, has: `"glances":[]`},
		{name: "the page stays", method: http.MethodGet, path: page, status: http.StatusOK, has: "Call Ana"},
		{name: "an unknown feature", method: http.MethodPut, path: "/site/features/nothing", body: off, status: http.StatusNotFound},

		{name: "sign out", method: http.MethodDelete, path: session, status: http.StatusOK},
		{name: "nothing after it", method: http.MethodGet, path: bot, status: http.StatusUnauthorized},
	}

	for _, step := range steps {
		status, answer := browser.ask(step.method, step.path, step.body, step.headers...)
		if status != step.status || !strings.Contains(answer, step.has) || step.lacks != "" && strings.Contains(answer, step.lacks) {
			t.Errorf("%s: %d %.600s, want %d with %q and without %q", step.name, status, answer, step.status, step.has, step.lacks)
		}
	}

	cancel()

	err = stopped(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}
}
