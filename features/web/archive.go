package web

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	refreshEvery = 20 * time.Minute
	keptFor      = 60 * 24 * time.Hour
	// maxMatches is how many articles are compared for one search.
	maxMatches = 40
)

// archive keeps the articles of the feeds, so that a search needs no other
// server and finds what a feed no longer lists.
type archive struct {
	store *store
	open  browser
	feeds []string
	log   *slog.Logger
}

func newArchive(ctx context.Context, host module.Host, open browser, feeds []string) (*archive, error) {
	kept, err := newStore(ctx, host.Database)
	if err != nil {
		return nil, err
	}

	return &archive{store: kept, open: open, feeds: feeds, log: host.Log}, nil
}

// refresh is a module.Job.
func (a *archive) refresh(ctx context.Context, _ messaging.Transport, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	oldest := now.Add(-keptFor)

	// An old article would be dropped again at once.
	recent := slices.DeleteFunc(a.read(ctx), func(article page) bool { return article.published.Before(oldest) })

	err := a.store.add(ctx, recent)
	if err != nil {
		return err
	}

	return a.store.forgetBefore(ctx, oldest)
}

// read is what all the feeds list now.
func (a *archive) read(ctx context.Context) []page {
	var group sync.WaitGroup

	read := make([][]page, len(a.feeds))

	for position, address := range a.feeds {
		group.Go(func() {
			articles, err := a.open.readFeed(ctx, address)
			if err != nil {
				a.log.WarnContext(ctx, "a feed was not read", "error", err)
			}

			read[position] = articles
		})
	}

	group.Wait()

	return slices.Concat(read...)
}

// search is a source.
func (a *archive) search(ctx context.Context, words []string, _ string) ([]page, error) {
	// The quotes keep a word from being read as an operator of the index.
	return a.store.search(ctx, `"`+strings.Join(words, `"* OR "`)+`"*`)
}
