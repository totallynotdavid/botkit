package botkittest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const doorToken = "the-token-of-the-door"

// newDoor is a module with a hook for anybody and one for the operator.
func newDoor(context.Context, module.Host) (module.Module, error) {
	knock := func(request *http.Request, transport messaging.Transport) (module.Response, error) {
		name := request.FormValue("name")

		_, err := transport.SendText(request.Context(), "general", name+" knocks.")

		return module.Response{Status: http.StatusOK, Notice: &module.Notice{Title: "Hello " + name, Text: "Somebody comes."}}, err
	}

	open := func(*http.Request, messaging.Transport) (module.Response, error) {
		return module.Response{Status: http.StatusOK, Body: "open"}, nil
	}

	return module.Module{Name: "door", About: "Opens.", Hooks: []module.Hook{
		{Pattern: "GET /knock", Public: true, Handle: knock},
		{Pattern: "POST /open", Handle: open},
	}}, nil
}

func house() botkit.Bot {
	return botkit.Bot{
		Name: "house", HTTP: true, Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{newDoor},
	}
}

func TestAPublicHookAnswersABrowserWithAPage(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, house())

	page, answer := room.Request(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/knock?name=%3Cb%3EAna", nil))
	if answer.Text() != "<b>Ana knocks." {
		t.Errorf("the bot said %q", answer.Text())
	}

	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, "Hello &lt;b&gt;Ana") || strings.Contains(body, "<b>") {
		t.Errorf("got %d %s, want the name as text", page.Code, body)
	}

	if policy := page.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'none'") {
		t.Errorf("the page has the policy %q", policy)
	}
}

func TestOnlyTheTokenOpensAHookThatIsNotPublic(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, token, sent string
		status            int
	}{
		{"the token", doorToken, doorToken, http.StatusOK},
		{"another", doorToken, "guess", http.StatusUnauthorized},
		{"none set and none sent", "", "", http.StatusUnauthorized},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			room := botkittest.NewServer(t, house(), botkittest.Setting("BOTKIT_HTTP_TOKEN", test.token))

			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/open", nil)
			request.Header.Set("Authorization", "Bearer "+test.sent)

			answer, _ := room.Request(request)
			if answer.Code != test.status {
				t.Errorf("got %d, want %d", answer.Code, test.status)
			}
		})
	}
}
