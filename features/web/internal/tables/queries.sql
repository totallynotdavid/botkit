-- name: AddArticle :exec
INSERT INTO web_articles (link, title, text, published) VALUES (@link, @title, @text, @published)
ON CONFLICT (link) DO NOTHING;

-- name: ForgetArticlesBefore :exec
DELETE FROM web_articles WHERE published < @published;

-- A word in the title counts five times as much as one in the text.
-- name: SearchArticles :many
SELECT a.link, a.title, a.text, a.published
FROM web_articles_words AS w JOIN web_articles AS a ON a.id = w.rowid
WHERE web_articles_words MATCH @words ORDER BY bm25(web_articles_words, 5) LIMIT CAST(@most AS INTEGER);
