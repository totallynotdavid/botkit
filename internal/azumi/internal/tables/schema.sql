-- Times are Unix seconds unless a table says otherwise, and 0 is never.

-- The one conversation that each chat has with the bot.
CREATE TABLE IF NOT EXISTS azumi_exchanges (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    asker TEXT NOT NULL,
    question TEXT NOT NULL,
    used TEXT NOT NULL,
    answer TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_exchanges_chat ON azumi_exchanges (chat, id);

-- A call is one use of what is limited, of the kind that says what. Times here and in
-- the quotas are Unix milliseconds.
CREATE TABLE IF NOT EXISTS azumi_calls (
    person TEXT NOT NULL,
    kind TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_calls_person ON azumi_calls (person, kind, at);
CREATE TABLE IF NOT EXISTS azumi_quotas (
    person TEXT PRIMARY KEY,
    per_minute INTEGER NOT NULL,
    note TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

-- The chat is empty for what holds in every chat.
CREATE TABLE IF NOT EXISTS azumi_memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    author TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_memories_chat ON azumi_memories (chat);

-- done_at is 0 while the item is open.
CREATE TABLE IF NOT EXISTS azumi_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    done_by TEXT NOT NULL DEFAULT '',
    done_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS azumi_items_chat ON azumi_items (chat, done_at);

-- A person has one reminder in a chat. every is minutes, or 0 for one that runs once,
-- and runs counts how often it has started.
CREATE TABLE IF NOT EXISTS azumi_reminders (
    chat TEXT NOT NULL,
    person TEXT NOT NULL,
    community TEXT NOT NULL,
    is_group INTEGER NOT NULL,
    name TEXT NOT NULL,
    task TEXT NOT NULL,
    every INTEGER NOT NULL,
    times INTEGER NOT NULL,
    runs INTEGER NOT NULL,
    next_at INTEGER NOT NULL,
    PRIMARY KEY (chat, person)
);
CREATE INDEX IF NOT EXISTS azumi_reminders_next ON azumi_reminders (next_at);

-- A row is one call of a model, of the kind that says what for. micros has no price for
-- the characters that were spoken.
CREATE TABLE IF NOT EXISTS azumi_usage (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL,
    model TEXT NOT NULL,
    input INTEGER NOT NULL,
    cached INTEGER NOT NULL,
    output INTEGER NOT NULL,
    searches INTEGER NOT NULL,
    micros INTEGER NOT NULL,
    characters INTEGER NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_usage_at ON azumi_usage (at);

-- Every chat uses the same stickers. chat is where one was first seen, or empty once that
-- chat is gone, and digest is of its picture and its sound as they were sent. One without
-- an about waits for the model to look at it from look_at on, which looks counts.
CREATE TABLE IF NOT EXISTS azumi_stickers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    digest BLOB NOT NULL UNIQUE,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    about TEXT NOT NULL,
    picture BLOB NOT NULL,
    animated INTEGER NOT NULL,
    sound BLOB,
    sound_mime TEXT NOT NULL,
    seconds INTEGER NOT NULL,
    looks INTEGER NOT NULL DEFAULT 0,
    look_at INTEGER NOT NULL DEFAULT 0,
    at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS azumi_supporters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    via TEXT NOT NULL,
    weight INTEGER NOT NULL,
    note TEXT NOT NULL,
    since INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_identities (
    identity TEXT PRIMARY KEY,
    supporter INTEGER NOT NULL REFERENCES azumi_supporters (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS azumi_identities_supporter ON azumi_identities (supporter);

-- proposer is null for what the operator added, and settled_at is 0 until the item is
-- shipped or declined.
CREATE TABLE IF NOT EXISTS azumi_roadmap (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL,
    detail TEXT NOT NULL,
    state TEXT NOT NULL,
    proposer INTEGER REFERENCES azumi_supporters (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    settled_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS azumi_votes (
    item INTEGER NOT NULL REFERENCES azumi_roadmap (id) ON DELETE CASCADE,
    supporter INTEGER NOT NULL REFERENCES azumi_supporters (id) ON DELETE CASCADE,
    PRIMARY KEY (item, supporter)
);

-- There is one account. Its token is empty for the GitHub App of the settings. The log
-- has every change that the bot made or is making.
CREATE TABLE IF NOT EXISTS azumi_github (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    token TEXT NOT NULL,
    hint TEXT NOT NULL,
    login TEXT NOT NULL,
    scopes TEXT NOT NULL,
    since INTEGER NOT NULL,
    owner TEXT NOT NULL DEFAULT '',
    only_chosen INTEGER NOT NULL DEFAULT 0,
    may_open INTEGER NOT NULL DEFAULT 0,
    may_comment INTEGER NOT NULL DEFAULT 0,
    may_create INTEGER NOT NULL DEFAULT 0,
    may_commit INTEGER NOT NULL DEFAULT 0,
    may_publish INTEGER NOT NULL DEFAULT 0,
    may_be_public INTEGER NOT NULL DEFAULT 0,
    per_day INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_github_chats (chat TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS azumi_github_repos (
    name TEXT PRIMARY KEY COLLATE NOCASE,
    since INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_github_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    at INTEGER NOT NULL,
    chat TEXT NOT NULL,
    who TEXT NOT NULL,
    action TEXT NOT NULL,
    repo TEXT NOT NULL,
    detail TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_github_log_at ON azumi_github_log (at);

-- A row is a message that someone wrote in a chat that the bot reads along in. kind is
-- empty for a text. for_bot is set on what people asked the bot and on what it said,
-- which is no talk among people. note says what is in the picture, once the model looked
-- at it.
CREATE TABLE IF NOT EXISTS azumi_journal (
    number INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    community TEXT NOT NULL,
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    for_bot INTEGER NOT NULL,
    kind TEXT NOT NULL,
    text TEXT NOT NULL,
    picture BLOB,
    note TEXT NOT NULL DEFAULT '',
    looks INTEGER NOT NULL DEFAULT 0,
    at INTEGER NOT NULL,
    UNIQUE (chat, id)
);
CREATE INDEX IF NOT EXISTS azumi_journal_chat ON azumi_journal (chat, number);
CREATE INDEX IF NOT EXISTS azumi_journal_at ON azumi_journal (at);

-- A row sends what was written in source to target. upto is the number of the last
-- message in the journal that a summary covered, and since is when that summary was made.
-- looked is until when the pattern was compared with the clock.
CREATE TABLE IF NOT EXISTS azumi_summaries (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    source TEXT NOT NULL,
    target TEXT NOT NULL,
    pattern TEXT NOT NULL,
    is_on INTEGER NOT NULL,
    upto INTEGER NOT NULL,
    since INTEGER NOT NULL,
    looked INTEGER NOT NULL,
    sent INTEGER NOT NULL DEFAULT 0,
    problem TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS azumi_summaries_source ON azumi_summaries (source);

-- every is in minutes, and quiet_from and quiet_to are hours. upto is the number of the
-- last message in the journal that the bot looked at. A saying is one time that the bot
-- joined in.
CREATE TABLE IF NOT EXISTS azumi_joining (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    every INTEGER NOT NULL,
    fewest INTEGER NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    note TEXT NOT NULL,
    upto INTEGER NOT NULL,
    looked INTEGER NOT NULL DEFAULT 0,
    problem TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS azumi_sayings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_sayings_chat ON azumi_sayings (chat, id);

-- The log says who was warned or removed, who asked, or '' when the bot acted on its own,
-- and why.
CREATE TABLE IF NOT EXISTS azumi_removals (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    on_request INTEGER NOT NULL,
    on_own INTEGER NOT NULL,
    warns_first INTEGER NOT NULL,
    warn_hours INTEGER NOT NULL,
    most INTEGER NOT NULL,
    note TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_removal_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    person TEXT NOT NULL,
    name TEXT NOT NULL,
    asked_by TEXT NOT NULL,
    outcome TEXT NOT NULL,
    why TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_removal_log_chat ON azumi_removal_log (chat, at);

-- A row is a group that hears how the project stands. quiet_from and quiet_to are hours,
-- and ends is when the bot stops. position, votes and gap are what it said the last time,
-- where position 0 is never. told is how often it did on day. cheers has a line for each.
CREATE TABLE IF NOT EXISTS azumi_leaderboard (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    pattern TEXT NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    only_news INTEGER NOT NULL,
    picture INTEGER NOT NULL,
    language TEXT NOT NULL,
    note TEXT NOT NULL,
    ends INTEGER NOT NULL,
    looked INTEGER NOT NULL,
    position INTEGER NOT NULL DEFAULT 0,
    votes INTEGER NOT NULL DEFAULT 0,
    gap INTEGER NOT NULL DEFAULT 0,
    day TEXT NOT NULL DEFAULT '',
    told INTEGER NOT NULL DEFAULT 0,
    sent INTEGER NOT NULL DEFAULT 0,
    cheers TEXT NOT NULL DEFAULT '',
    problem TEXT NOT NULL DEFAULT ''
);
