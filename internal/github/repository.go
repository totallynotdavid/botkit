package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MaxListed is the most that GitHub lists at once.
const MaxListed = 100

// Repository is what GitHub says about one.
type Repository struct {
	Name        string    `json:"full_name"`
	Link        string    `json:"html_url"`
	Description string    `json:"description"`
	Homepage    string    `json:"homepage"`
	Language    string    `json:"language"`
	Topics      []string  `json:"topics"`
	Stars       int       `json:"stargazers_count"`
	Forks       int       `json:"forks_count"`
	Open        int       `json:"open_issues_count"`
	Pushed      time.Time `json:"pushed_at"`
	Branch      string    `json:"default_branch"`
	IsPrivate   bool      `json:"private"`
	IsArchived  bool      `json:"archived"`
	HasIssues   bool      `json:"has_issues"`
	License     struct {
		Name string `json:"name"`
	} `json:"license"`
	// Permissions are those of the account.
	Permissions struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

// Release is a version that a repository published.
type Release struct {
	Tag       string    `json:"tag_name"`
	Published time.Time `json:"published_at"`
}

// Account is who a token belongs to.
type Account struct {
	Login string `json:"login"`
	// Scopes are what a classic token may do. A fine-grained one has none, because it
	// does not tell.
	Scopes []string `json:"-"`
}

// Account asks who the token belongs to, which also shows that it works.
func (c Client) Account(ctx context.Context) (Account, error) {
	if c.app != nil {
		return c.app.account(ctx)
	}

	var own Account

	answer, err := c.api.Send(ctx, http.MethodGet, "/user", nil)
	if err != nil {
		return Account{}, explain(http.MethodGet, err)
	}

	err = json.Unmarshal(answer.Body, &own)
	if err != nil {
		return Account{}, fmt.Errorf("read who the token belongs to: %w", err)
	}

	for scope := range strings.SplitSeq(answer.Header.Get("X-Oauth-Scopes"), ",") {
		if scope = strings.TrimSpace(scope); scope != "" {
			own.Scopes = append(own.Scopes, scope)
		}
	}

	return own, nil
}

// Organizations are those of the account that the token shows. An App is in none.
func (c Client) Organizations(ctx context.Context) ([]string, error) {
	if c.app != nil {
		return nil, nil
	}

	found, err := fetch[[]Account](ctx, c, "/user/orgs?per_page="+strconv.Itoa(MaxListed))
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(found))
	for _, one := range found {
		names = append(names, one.Login)
	}

	return names, nil
}

// Repository looks up the one called name.
func (c Client) Repository(ctx context.Context, name string) (Repository, error) {
	return fetch[Repository](ctx, c, "/repos/"+name)
}

// Repositories lists up to most of those that the account works on, the last
// changed first.
func (c Client) Repositories(ctx context.Context, most int) ([]Repository, error) {
	if c.app != nil {
		found, err := c.installed(ctx)

		return found[:min(len(found), most)], err
	}

	query := listing("pushed", most)
	query.Set("affiliation", "owner,collaborator,organization_member")

	return fetch[[]Repository](ctx, c, "/user/repos?"+query.Encode())
}

// installed lists every repository that the App was given, the last changed first.
// GitHub does not sort these, so all pages are needed.
func (c Client) installed(ctx context.Context) ([]Repository, error) {
	type page struct {
		Repositories []Repository `json:"repositories"`
	}

	var all []Repository

	for number := 1; ; number++ {
		found, err := fetch[page](ctx, c, fmt.Sprintf("/installation/repositories?per_page=%d&page=%d", MaxListed, number))
		if err != nil {
			return nil, err
		}

		all = append(all, found.Repositories...)

		if len(found.Repositories) < MaxListed {
			break
		}
	}

	slices.SortFunc(all, func(one, other Repository) int { return other.Pushed.Compare(one.Pushed) })

	return all, nil
}

// Release looks up the last one of a repository. It fails with ErrMissing when
// there is none.
func (c Client) Release(ctx context.Context, name string) (Release, error) {
	return fetch[Release](ctx, c, "/repos/"+name+"/releases/latest")
}

// Readme returns the text of it. It fails with ErrMissing when there is none.
func (c Client) Readme(ctx context.Context, name string) (string, error) {
	var found struct {
		Content []byte `json:"content"`
	}

	err := c.get(ctx, "/repos/"+name+"/readme", &found)

	return string(found.Content), err
}

// NewRepository is one to create.
type NewRepository struct {
	// Owner is an organization, or empty for the account itself.
	Owner       string `json:"-"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	IsPrivate   bool   `json:"private"`
	// HasReadme gives it a first commit, which files can be added to.
	HasReadme bool `json:"auto_init"`
}

// Create makes a repository.
func (c Client) Create(ctx context.Context, wanted NewRepository) (Repository, error) {
	path := "/user/repos"
	if wanted.Owner != "" {
		path = "/orgs/" + url.PathEscape(wanted.Owner) + "/repos"
	}

	var made Repository

	err := c.ask(ctx, http.MethodPost, path, wanted, &made)

	return made, err
}

// SetPrivate hides a repository, or shows it to everyone.
func (c Client) SetPrivate(ctx context.Context, name string, isPrivate bool) error {
	return c.ask(ctx, http.MethodPatch, "/repos/"+name, map[string]bool{"private": isPrivate}, nil)
}

// Site is a website that GitHub publishes from a repository.
type Site struct {
	URL    string `json:"html_url"`
	Status string `json:"status"`
	// IsNew is set when it was not published before.
	IsNew bool `json:"-"`
}

// IsReady reports whether the site opens already.
func (s Site) IsReady() bool { return s.Status == "built" }

// Publish makes a website of folder, "/" or "/docs", in branch. An empty branch is
// the main one. It builds a site again that exists already, from where it was.
func (c Client) Publish(ctx context.Context, name, branch, folder string) (Site, error) {
	var site Site

	pages := "/repos/" + name + "/pages"

	err := c.get(ctx, pages, &site)
	if err == nil {
		// Each commit builds it too, so nothing is lost when this is refused.
		//nolint:errcheck // see above.
		_ = c.ask(ctx, http.MethodPost, pages+"/builds", nil, nil)

		return site, nil
	}

	if !errors.Is(err, ErrMissing) {
		return Site{}, err
	}

	branch, err = c.branchOf(ctx, name, branch)
	if err != nil {
		return Site{}, err
	}

	source := map[string]any{"source": map[string]string{"branch": branch, "path": folder}}

	err = c.ask(ctx, http.MethodPost, pages, source, &site)
	if err != nil {
		return Site{}, err
	}

	site.IsNew = true

	return site, nil
}

func (c Client) branchOf(ctx context.Context, name, branch string) (string, error) {
	if branch != "" {
		return branch, nil
	}

	found, err := c.Repository(ctx, name)
	if err != nil {
		return "", fmt.Errorf("find the main branch: %w", err)
	}

	return found.Branch, nil
}
