-- Times are Unix seconds. A place is empty for a post to the chat it was planned
-- in.
CREATE TABLE IF NOT EXISTS posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    channel TEXT NOT NULL,
    place TEXT NOT NULL DEFAULT '',
    schedule TEXT NOT NULL,
    text TEXT NOT NULL,
    author TEXT NOT NULL,
    next_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_posts_due ON posts(next_at);

CREATE TABLE IF NOT EXISTS post_zones (
    community TEXT PRIMARY KEY NOT NULL,
    zone TEXT NOT NULL
);
