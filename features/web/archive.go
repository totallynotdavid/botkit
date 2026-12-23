package web

import (
	"context"
	"database/sql"
	"fmt"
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

// published is in Unix seconds. web_articles_words is the index of the words of
// web_articles, which the triggers keep up to date.
const archiveSchema = `
CREATE TABLE IF NOT EXISTS web_articles (
    id INTEGER PRIMARY KEY,
    link TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    text TEXT NOT NULL,
    published INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS web_articles_published ON web_articles (published);

CREATE VIRTUAL TABLE IF NOT EXISTS web_articles_words USING fts5(
    title, text, content='web_articles', content_rowid='id', tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER IF NOT EXISTS web_articles_added AFTER INSERT ON web_articles BEGIN
    INSERT INTO web_articles_words (rowid, title, text) VALUES (new.id, new.title, new.text);
END;

CREATE TRIGGER IF NOT EXISTS web_articles_removed AFTER DELETE ON web_articles BEGIN
    INSERT INTO web_articles_words (web_articles_words, rowid, title, text) VALUES ('delete', old.id, old.title, old.text);
END;
`

// archive keeps the articles of the feeds, so that a search needs no other
// server and finds what a feed no longer lists.
type archive struct {
	db    *sql.DB
	open  browser
	feeds []string
	log   *slog.Logger
}

func newArchive(ctx context.Context, host module.Host, open browser, feeds []string) (*archive, error) {
	_, err := host.Database.ExecContext(ctx, archiveSchema)
	if err != nil {
		return nil, fmt.Errorf("create the tables of web: %w", err)
	}

	return &archive{db: host.Database, open: open, feeds: feeds, log: host.Log}, nil
}

// refresh is a module.Job.
func (a *archive) refresh(ctx context.Context, _ messaging.Transport, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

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

	err := a.add(ctx, slices.Concat(read...), now)
	if err != nil {
		return err
	}

	_, err = a.db.ExecContext(ctx, `DELETE FROM web_articles WHERE published < ?`, now.Add(-keptFor).Unix())
	if err != nil {
		return fmt.Errorf("drop old articles: %w", err)
	}

	return nil
}

func (a *archive) add(ctx context.Context, articles []page, now time.Time) error {
	change, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("add articles: %w", err)
	}
	defer change.Rollback() //nolint:errcheck // it does nothing after the commit.

	for _, article := range articles {
		// An old article would be dropped again at once.
		if article.published.Before(now.Add(-keptFor)) {
			continue
		}

		_, err = change.ExecContext(ctx, `
			INSERT INTO web_articles (link, title, text, published) VALUES (?, ?, ?, ?) ON CONFLICT (link) DO NOTHING`,
			article.link, article.title, article.text, article.published.Unix())
		if err != nil {
			return fmt.Errorf("add an article: %w", err)
		}
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("add articles: %w", err)
	}

	return nil
}

// search is a source.
func (a *archive) search(ctx context.Context, words []string, _ string) ([]page, error) {
	// The quotes keep a word from being read as an operator of the index.
	match := `"` + strings.Join(words, `"* OR "`) + `"*`

	rows, err := a.db.QueryContext(ctx, `
		SELECT a.link, a.title, a.text, a.published
		FROM web_articles_words AS w JOIN web_articles AS a ON a.id = w.rowid
		WHERE web_articles_words MATCH ? ORDER BY bm25(web_articles_words, 5) LIMIT ?`, match, maxMatches)
	if err != nil {
		return nil, fmt.Errorf("search the articles: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err tells what went wrong.

	var found []page

	for rows.Next() {
		var (
			article   page
			published int64
		)

		err = rows.Scan(&article.link, &article.title, &article.text, &published)
		if err != nil {
			return nil, fmt.Errorf("read an article: %w", err)
		}

		article.published = time.Unix(published, 0)
		found = append(found, article)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the articles: %w", err)
	}

	return found, nil
}
