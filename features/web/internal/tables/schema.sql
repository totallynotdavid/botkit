-- published is in Unix seconds.
CREATE TABLE IF NOT EXISTS web_articles (
    id INTEGER PRIMARY KEY,
    link TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    text TEXT NOT NULL,
    published INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS web_articles_published ON web_articles (published);

-- The index of the words of web_articles, which the triggers keep up to date.
CREATE VIRTUAL TABLE IF NOT EXISTS web_articles_words USING fts5(
    title, text, content='web_articles', content_rowid='id', tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER IF NOT EXISTS web_articles_added AFTER INSERT ON web_articles BEGIN
    INSERT INTO web_articles_words (rowid, title, text) VALUES (new.id, new.title, new.text);
END;

CREATE TRIGGER IF NOT EXISTS web_articles_removed AFTER DELETE ON web_articles BEGIN
    INSERT INTO web_articles_words (web_articles_words, rowid, title, text) VALUES ('delete', old.id, old.title, old.text);
END;
