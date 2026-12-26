-- community is empty for a place that belongs to none: a community itself, or a
-- public channel.
CREATE TABLE IF NOT EXISTS places_made (
    place TEXT PRIMARY KEY NOT NULL,
    community TEXT NOT NULL,
    kind TEXT NOT NULL,
    name TEXT NOT NULL
);
