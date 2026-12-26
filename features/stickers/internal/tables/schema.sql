-- The stickers that each community asked the bot to keep. They stay until someone
-- removes them. person is who kept it.
CREATE TABLE IF NOT EXISTS stickers (
    community TEXT NOT NULL,
    name TEXT NOT NULL,
    person TEXT NOT NULL,
    animated INTEGER NOT NULL,
    data BLOB NOT NULL,
    sound BLOB,
    sound_seconds INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (community, name)
);
