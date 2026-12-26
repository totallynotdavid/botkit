-- Only sqlc reads this file. SQLite gives each FTS5 table a hidden column with the
-- name of the table, which MATCH and bm25 take, and sqlc does not know it.
ALTER TABLE web_articles_words ADD COLUMN web_articles_words TEXT NOT NULL;
