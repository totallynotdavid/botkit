package github

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Issue is one of a repository, or a pull request, which GitHub counts as one too.
type Issue struct {
	Number   int       `json:"number"`
	Title    string    `json:"title"`
	State    string    `json:"state"`
	Link     string    `json:"html_url"`
	Comments int       `json:"comments"`
	Updated  time.Time `json:"updated_at"`
	Author   Account   `json:"user"`
	Labels   []struct {
		Name string `json:"name"`
	} `json:"labels"`
	// Pull is nil for an issue.
	Pull *struct{} `json:"pull_request"`
}

// Issues lists up to most issues and pull requests in state, which is "open",
// "closed" or "all". The last changed is the first.
func (c Client) Issues(ctx context.Context, name, state string, most int) ([]Issue, error) {
	query := listing("updated", most)
	query.Set("state", state)

	return fetch[[]Issue](ctx, c, "/repos/"+name+"/issues?"+query.Encode())
}

// Search finds the issues with the words of about, and says how many there are in
// total.
func (c Client) Search(ctx context.Context, name, state, about string) (total int, issues []Issue, err error) {
	query := listing("updated", mostFound)
	// A colon would let the words ask for another repository.
	query.Set("q", "repo:"+name+" is:issue state:"+state+" "+strings.ReplaceAll(about, ":", " "))

	var found struct {
		Total int     `json:"total_count"`
		Items []Issue `json:"items"`
	}

	err = c.get(ctx, "/search/issues?"+query.Encode(), &found)

	return found.Total, found.Items, err
}

// Draft is an issue to open.
type Draft struct {
	Title string `json:"title"`
	// Body is in Markdown.
	Body   string   `json:"body"`
	Labels []string `json:"labels,omitempty"`
}

// OpenIssue opens an issue in the repository called name.
func (c Client) OpenIssue(ctx context.Context, name string, draft Draft) (Issue, error) {
	var opened Issue

	err := c.ask(ctx, http.MethodPost, "/repos/"+name+"/issues", draft, &opened)

	return opened, err
}

// Comment writes below an issue or a pull request, and returns the link of it.
func (c Client) Comment(ctx context.Context, name string, number int, text string) (link string, err error) {
	var written Issue

	path := "/repos/" + name + "/issues/" + strconv.Itoa(number) + "/comments"
	err = c.ask(ctx, http.MethodPost, path, map[string]string{"body": text}, &written)

	return written.Link, err
}
