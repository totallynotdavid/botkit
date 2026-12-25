// Package board reads the votes of a leaderboard, and says how one of its projects
// stands.
package board

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/risinghq/botkit/internal/rest"
)

const (
	feed    = "/api/leaderboard"
	timeout = 8 * time.Second
	// fresh is how long a reading answers for, so that a busy chat costs the board
	// one request.
	fresh = 20 * time.Second
)

var (
	errNoProject = errors.New("the board does not have the project")
	errBadFeed   = errors.New("the board sent something else than votes")
)

// Client reads one board for one project.
type Client struct {
	project string
	api     rest.Client

	mu     sync.Mutex
	last   Standing
	readAt time.Time
}

// New returns the client of the board at address, for the project that the board
// knows by the name project in its links.
func New(address, project string) *Client {
	return &Client{project: project, api: rest.Client{
		HTTP: &http.Client{Timeout: timeout}, URL: strings.TrimRight(address, "/"),
		Header: http.Header{"Accept": {"application/json"}},
	}}
}

// Standing is how the project stands at now.
func (c *Client) Standing(ctx context.Context, now time.Time) (Standing, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	age := now.Sub(c.readAt)
	if !c.readAt.IsZero() && age >= 0 && age < fresh {
		return c.last, nil
	}

	var sent payload

	err := c.api.Ask(ctx, http.MethodGet, feed, nil, &sent)
	if err != nil {
		return Standing{}, fmt.Errorf("read the leaderboard: %w", err)
	}

	stands, err := sent.standing(c.project)
	if err != nil {
		return Standing{}, err
	}

	c.last, c.readAt = stands, now

	return stands, nil
}

// payload is what a board sends.
type payload struct {
	Projects []project `json:"projects"`
	// UpdatedAt is when the board last counted.
	UpdatedAt string `json:"updatedAt"`
	// IsLive is false while the board shows an old count. A board can leave it out.
	IsLive *bool `json:"live"`
}

type project struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Votes *int   `json:"votes"`
	// IsStale marks a count that could not be read again.
	IsStale bool `json:"stale"`
}

func (p *payload) check() error {
	if len(p.Projects) == 0 {
		return errBadFeed
	}

	for _, one := range p.Projects {
		if one.Slug == "" || one.Name == "" || one.Votes == nil || *one.Votes < 0 {
			return errBadFeed
		}
	}

	return nil
}

func (p *payload) standing(slug string) (Standing, error) {
	err := p.check()
	if err != nil {
		return Standing{}, err
	}

	index := slices.IndexFunc(p.Projects, func(one project) bool { return one.Slug == slug })
	if index < 0 {
		return Standing{}, fmt.Errorf("%w %q", errNoProject, slug)
	}

	own := p.Projects[index]
	stands := Standing{
		Name: own.Name, Votes: *own.Votes, Of: len(p.Projects), Position: 1,
		IsCurrent: !own.IsStale && (p.IsLive == nil || *p.IsLive),
	}

	// A board without a time that can be read is one whose time is not known.
	stands.CountedAt, _ = time.Parse(time.RFC3339, p.UpdatedAt) //nolint:errcheck // see above.

	for _, one := range p.Projects {
		stands.Total += *one.Votes

		if *one.Votes > stands.Votes {
			stands.Position++
		}

		if one.Slug != slug && *one.Votes == stands.Votes {
			stands.IsTied = true
		}
	}

	stands.Next, stands.First, stands.Chaser = p.around(stands.Votes)

	return stands, nil
}

// around finds the nearest places above and below votes, and the first one.
func (p *payload) around(votes int) (next, first, chaser *Place) {
	above, top, below := -1, votes, -1

	for _, one := range p.Projects {
		count := *one.Votes
		top = max(top, count)

		if count > votes && (above < 0 || count < above) {
			above = count
		}

		if count < votes {
			below = max(below, count)
		}
	}

	if above >= 0 {
		next, first = p.place(above, above-votes), p.place(top, top-votes)
	}

	if below >= 0 {
		chaser = p.place(below, votes-below)
	}

	return next, first, chaser
}

func (p *payload) place(votes, gap int) *Place {
	found := &Place{Votes: votes, Gap: gap}

	for _, one := range p.Projects {
		if *one.Votes == votes {
			found.Names = append(found.Names, one.Name)
		}
	}

	return found
}
