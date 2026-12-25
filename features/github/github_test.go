package github_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/github"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func newRoom(t *testing.T, opts ...botkittest.Option) *botkittest.Room {
	t.Helper()

	return newRoomOn(t, http.NewServeMux(), opts...)
}

// newRoomOn adds the repositories of a made-up GitHub to mux, and uses it.
func newRoomOn(t *testing.T, mux *http.ServeMux, opts ...botkittest.Option) *botkittest.Room {
	t.Helper()

	answer := func(pattern, token, body string) {
		mux.HandleFunc(pattern, func(writer http.ResponseWriter, req *http.Request) {
			if got := req.Header.Get("Authorization"); got != token {
				t.Errorf("%s came with the token %q, want %q", req.URL, got, token)
			}

			_, err := io.WriteString(writer, body)
			if err != nil {
				t.Errorf("answer %s: %v", req.URL, err)
			}
		})
	}

	answer("GET /repos/cats/cat", "", `{"full_name": "cats/cat", "description": "A cat", "stargazers_count": 9}`)
	answer("GET /repos/cats/cat/readme", "", `{"content": "IyBN\nZW93\n"}`)
	answer("GET /repos/Home/bot", "Bearer key", `{"full_name": "home/bot"}`)
	answer("GET /repos/Home/bot/releases/latest", "Bearer key",
		`{"tag_name": "v1", "published_at": "2026-01-02T00:00:00Z"}`)
	answer("POST /repos/home/bot/issues", "Bearer key", `{"html_url": "https://github.com/home/bot/issues/7"}`)
	mux.HandleFunc("GET /search/issues", func(writer http.ResponseWriter, req *http.Request) {
		if got := req.URL.Query().Get("q"); got != "repo:cats/cat is:issue state:open food repo home/secret" {
			t.Errorf("searched %q", got)
		}

		_, err := io.WriteString(writer, `{"total_count": 1, "items": [{"number": 3, "title": "Hungry", "html_url": "link"}]}`)
		if err != nil {
			t.Error(err)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return botkittest.NewServer(t, botkit.Bot{
		Name: "coder", Platforms: []messaging.Platform{discord.Platform()},
		Modules: []module.New{botkittest.Puppet, github.New},
	}, append(opts, botkittest.Setting("GITHUB_API_URL", server.URL))...)
}

func TestAnAIReadsRepositories(t *testing.T) {
	t.Parallel()

	room := newRoom(t, botkittest.Setting("GITHUB_TOKEN", "key"), botkittest.Setting("GITHUB_REPOS", "home/bot"))

	// #nosec G101 -- no secret is in them.
	for use, want := range map[string]string{
		`read_github_repo {"repo": "https://github.com/cats/cat/issues"}`:                            "Last release: none\n\nReadme:\n# Meow",
		`read_github_repo {"repo": "Home/bot"}`:                                                      "Last release: v1 of 2026-01-02\n\nReadme:\n",
		`read_github_repo {"repo": "home/secret"}`:                                                   "error: GitHub has no such repository, or this account cannot see it.",
		`read_github_repo {"repo": "home/.."}`:                                                       "error: That is not a repository. Write it as owner/name.",
		`list_github_issues {"repo": "cats/cat", "state": "open", "about": "food repo:home/secret"}`: "#3 Hungry | 0001-01-01 | 0 comments | link",
	} {
		if got := room.Write("ana", "use "+use).Text(); !strings.HasSuffix(got, want) {
			t.Errorf("%s: got %q, want %q at the end", use, got, want)
		}
	}
}

func TestAnAIOpensAnIssueOnceItIsConfirmed(t *testing.T) {
	t.Parallel()

	const opens = `use open_github_issue {"title": "Broken", "body": "It fails", "repo": `

	room := newRoom(t, botkittest.Setting("GITHUB_TOKEN", "key"), botkittest.Setting("GITHUB_REPOS", "other/one, home/bot"))

	if got := room.Write("ana", opens+`"cats/cat"}`).Text(); !strings.Contains(got, "only be opened in other/one, home/bot") {
		t.Errorf("in a repository of someone else, the tool said %q", got)
	}

	if got := room.Write("ana", opens+`"home/bot"}`).Text(); !strings.Contains(got, "It fails\n\nOpen this issue in home/bot?") {
		t.Errorf("the bot asked %q", got)
	}

	if got := room.Write("ana", "no").Text(); !strings.Contains(got, "nothing changed") {
		t.Errorf("after a no, the tool said %q", got)
	}

	room.Write("ana", opens+`"home/bot"}`)

	if got := room.Write("ana", "yes").Text(); got != "Opened: https://github.com/home/bot/issues/7" {
		t.Errorf("after a yes, the tool said %q", got)
	}

	if got := newRoom(t).Write("ana", opens+`"home/bot"}`).Text(); !strings.HasPrefix(got, "error: ") {
		t.Errorf("without a token, the tool said %q", got)
	}
}
