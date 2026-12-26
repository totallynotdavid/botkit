-- Times are Unix seconds. An event's number is never used again, so an old
-- announcement cannot answer a new event.
CREATE TABLE IF NOT EXISTS events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    title TEXT NOT NULL,
    zone TEXT NOT NULL,
    starts_at INTEGER NOT NULL,
    remind_at INTEGER NOT NULL
);

-- An answer belongs to an account, and a new one replaces it under a higher id:
-- the newest of a person's accounts is the one that counts. chat is where they
-- wrote it, or empty once that place is gone, and mention is how to name them there.
CREATE TABLE IF NOT EXISTS event_answers (
    id INTEGER PRIMARY KEY,
    event INTEGER NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    address TEXT NOT NULL,
    chat TEXT NOT NULL,
    mention TEXT NOT NULL,
    going INTEGER NOT NULL,
    reminded INTEGER NOT NULL,
    UNIQUE (event, address)
);
