-- Times are Unix seconds. A connection is two rows, one for each side, and chat
-- and name are those of other. Connections are pairs: what A agrees with B gives
-- C nothing in A, even when B is connected to both.
CREATE TABLE IF NOT EXISTS connected_communities (
    community TEXT NOT NULL,
    other TEXT NOT NULL,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (community, other)
);

-- A community has at most one code. The first community to write it is claimed_by,
-- and no other can write it after that, so the one that is confirmed is the one
-- that was named.
CREATE TABLE IF NOT EXISTS connection_codes (
    community TEXT PRIMARY KEY NOT NULL,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    code TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    claimed_by TEXT,
    claimed_chat TEXT,
    claimed_name TEXT
);

CREATE TABLE IF NOT EXISTS connected_feeds (
    community TEXT NOT NULL,
    feed TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (community, feed)
);
