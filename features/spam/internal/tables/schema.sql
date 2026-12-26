-- The members who joined while the bot watched, with how many of their messages it
-- let through.
CREATE TABLE IF NOT EXISTS spam_newcomers (
    community TEXT NOT NULL,
    user TEXT NOT NULL,
    kept INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (community, user)
);

-- at is in Unix seconds.
CREATE TABLE IF NOT EXISTS spam_removed (
    id INTEGER PRIMARY KEY,
    community TEXT NOT NULL,
    user TEXT NOT NULL,
    name TEXT NOT NULL,
    reason TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS spam_samples (
    community TEXT NOT NULL,
    text TEXT NOT NULL,
    PRIMARY KEY (community, text)
);

CREATE TABLE IF NOT EXISTS spam_words (
    community TEXT NOT NULL,
    word TEXT NOT NULL,
    PRIMARY KEY (community, word)
);
