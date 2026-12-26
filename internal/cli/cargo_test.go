package cli_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const otherGroup messaging.Address = "120363000000000001@g.us"

// boxes is a module that keeps three boxes for a group: one that can go, one that
// does not fit elsewhere, and one that breaks after it has written.
func boxes(handled func(context.Context, messaging.Message, *messaging.Chat) error) module.New {
	return func(ctx context.Context, host module.Host) (module.Module, error) {
		_, err := host.Database.ExecContext(ctx, `
CREATE TABLE boxes (name TEXT PRIMARY KEY, chat TEXT NOT NULL);
INSERT INTO boxes VALUES ('light', '`+string(group)+`'), ('heavy', '`+string(group)+`'), ('broken', '`+string(group)+`')`)
		if err != nil {
			return module.Module{}, fmt.Errorf("make the boxes: %w", err)
		}

		list := func(ctx context.Context, chat messaging.Address) ([]module.Load, error) {
			var names string

			err := host.Database.QueryRowContext(ctx,
				`SELECT COALESCE(group_concat(name), '') FROM (SELECT name FROM boxes WHERE chat = ? ORDER BY name)`, chat).Scan(&names)
			if err != nil {
				return nil, fmt.Errorf("list the boxes: %w", err)
			}

			return []module.Load{{ID: "all", Label: names}}, nil
		}

		carry := func(ctx context.Context, change *sql.Tx, trip module.Trip) error {
			if trip.Load == "heavy" {
				return messaging.Refuse("It is too heavy.")
			}

			var carried string

			err := change.QueryRowContext(ctx, `UPDATE boxes SET chat = ? WHERE chat = ? AND name = ? RETURNING name`,
				trip.To, trip.From, trip.Load).Scan(&carried)

			switch {
			case errors.Is(err, sql.ErrNoRows):
				return module.ErrNoLoad
			case err != nil:
				return fmt.Errorf("carry a box: %w", err)
			case carried == "broken":
				return errors.New("the disk at /private is full") //nolint:err113 // any error that is no refusal.
			}

			return nil
		}

		return module.Module{Name: "boxes", About: "Keeps boxes.", OnMessage: handled, Carries: []module.Cargo{
			{Title: "Boxes", List: list, Carry: carry},
			{Title: "Walls", Stays: "They hold the roof."},
		}}, nil
	}
}

func TestTheWebsiteTakesEachThingOnItsOwn(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	app, client := newSpy(), fake.New()

	cmd := siteBot()
	cmd.Configure = setUpBy(boxes(app.Handle))

	url, done := listening(ctx, t, cmd, client)

	err := client.WaitConnected(ctx)
	if err != nil {
		t.Fatal(err)
	}

	for _, chat := range []messaging.Address{group, otherGroup} {
		client.Deliver(messaging.Message{Sender: alice, Chat: chat, Community: chat, Group: true})
		handledBy(t, app)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}

	browser := &visitor{t: t, url: url, client: http.Client{Jar: jar}}

	const (
		cargo = "/site/cargo"
		here  = cargo + "/" + string(group)
		there = cargo + "/" + string(otherGroup)
		all   = `{"to":"` + string(otherGroup) + `","loads":[{"kind":"Boxes","id":"light"},{"kind":"Boxes","id":"heavy"},` +
			`{"kind":"Boxes","id":"broken"},{"kind":"Boxes","id":"gone"},{"kind":"Walls","id":"light"}]}`
	)

	steps := []struct {
		name, method, path, body string
		status                   int
		has                      string
	}{
		{"a stranger moves nothing", http.MethodPost, here, all, http.StatusUnauthorized, ""},
		{"sign in", http.MethodPost, "/site/session", `{"password":"` + sitePassword + `"}`, http.StatusOK, ""},
		{"the bot has cargo", http.MethodGet, "/site/bot", "", http.StatusOK, `"moves":true`},
		{"what stays", http.MethodGet, cargo, "", http.StatusOK, `"stays":[{"title":"Walls","why":"They hold the roof."}]`},
		{"what there is", http.MethodGet, here, "", http.StatusOK, `"label":"broken,heavy,light"`},
		{"nothing chosen", http.MethodPost, here, `{"to":"x","loads":[]}`, http.StatusUnprocessableEntity, "Choose what to take."},
		{
			"no destination", http.MethodPost, here, `{"loads":[{"kind":"Boxes","id":"light"}]}`,
			http.StatusUnprocessableEntity, "Choose the group it goes to.",
		},
		{
			"one goes", http.MethodPost, here, all, http.StatusOK,
			`{"done":1,"left":[{"kind":"Boxes","id":"heavy","why":"It is too heavy."},` +
				`{"kind":"Boxes","id":"broken","why":"The bot could not do that. Its log has the reason."},` +
				`{"kind":"Boxes","id":"gone","why":"It is no longer in that chat."},` +
				`{"kind":"Walls","id":"light","why":"The bot could not do that. Its log has the reason."}]}`,
		},
		{"the others are where they were", http.MethodGet, here, "", http.StatusOK, `"label":"broken,heavy"`},
		{"and it arrived", http.MethodGet, there, "", http.StatusOK, `"label":"light"`},
	}

	for _, step := range steps {
		status, answer := browser.ask(step.method, step.path, step.body)
		if status != step.status || !strings.Contains(answer, step.has) {
			t.Errorf("%s: %d %.900s, want %d with %q", step.name, status, answer, step.status, step.has)
		}
	}

	cancel()

	err = stopped(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}
}
