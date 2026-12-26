-- A ticket has no chat while the bot is making it. claimer is the name of who took
-- it.
CREATE TABLE IF NOT EXISTS tickets_open (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    opener TEXT NOT NULL,
    chat TEXT NOT NULL DEFAULT '',
    claimer TEXT NOT NULL DEFAULT '',
    UNIQUE (community, opener)
);

-- at is in Unix seconds.
CREATE TABLE IF NOT EXISTS tickets_lines (
    ticket INTEGER NOT NULL,
    name TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS tickets_desks (
    community TEXT PRIMARY KEY NOT NULL,
    role TEXT NOT NULL DEFAULT '',
    log TEXT NOT NULL DEFAULT ''
);
