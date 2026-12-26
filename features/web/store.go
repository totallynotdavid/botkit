package web

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/web/internal/tables"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

type store struct {
	database *sql.DB
	queries  *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the tables of web: %w", err)
	}

	return &store{database: database, queries: tables.New(database)}, nil
}

// add keeps the articles whose link is new.
func (s *store) add(ctx context.Context, articles []page) error {
	err := module.Together(ctx, s.database, func(change *sql.Tx) error {
		queries := s.queries.WithTx(change)

		for _, article := range articles {
			err := queries.AddArticle(ctx, tables.AddArticleParams{
				Link: article.link, Title: article.title, Text: article.text, Published: article.published.Unix(),
			})
			if err != nil {
				return fmt.Errorf("add an article: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("add articles: %w", err)
	}

	return nil
}

func (s *store) forgetBefore(ctx context.Context, oldest time.Time) error {
	err := s.queries.ForgetArticlesBefore(ctx, oldest.Unix())
	if err != nil {
		return fmt.Errorf("drop old articles: %w", err)
	}

	return nil
}

// search takes a match in the syntax of FTS5. The best article comes first.
func (s *store) search(ctx context.Context, match string) ([]page, error) {
	rows, err := s.queries.SearchArticles(ctx, tables.SearchArticlesParams{Words: match, Most: maxMatches})
	if err != nil {
		return nil, fmt.Errorf("search the articles: %w", err)
	}

	found := make([]page, 0, len(rows))
	for _, row := range rows {
		found = append(found, page{
			link: row.Link, title: row.Title, text: row.Text, published: time.Unix(row.Published, 0),
		})
	}

	return found, nil
}
