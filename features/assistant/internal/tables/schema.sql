-- All times are Unix seconds.

-- An exchange is a question and its answer, and its parent is the one before it
-- in the thread. A long answer takes several messages, and a user may reply to
-- any of them.
CREATE TABLE IF NOT EXISTS assistant_exchanges (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    parent INTEGER NOT NULL,
    asker TEXT NOT NULL DEFAULT '',
    question TEXT NOT NULL,
    mime TEXT NOT NULL,
    picture BLOB,
    used TEXT NOT NULL DEFAULT '[]',
    answer TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_exchanges_at ON assistant_exchanges (at);
CREATE TABLE IF NOT EXISTS assistant_messages (
    chat TEXT NOT NULL,
    message TEXT NOT NULL,
    exchange INTEGER NOT NULL REFERENCES assistant_exchanges (id) ON DELETE CASCADE,
    PRIMARY KEY (chat, message)
);
CREATE INDEX IF NOT EXISTS assistant_messages_exchange ON assistant_messages (exchange);

-- A row is what one question cost. While the model works on it, it is an amount
-- set aside, so that questions asked at once cannot pass a limit together.
CREATE TABLE IF NOT EXISTS assistant_spending (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    person TEXT NOT NULL,
    community TEXT NOT NULL,
    chat TEXT NOT NULL,
    micros INTEGER NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_spending_person ON assistant_spending (person, at);
CREATE INDEX IF NOT EXISTS assistant_spending_community ON assistant_spending (community, at);

-- Memories stay until someone asks the bot to forget them.
CREATE TABLE IF NOT EXISTS assistant_memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_memories_chat ON assistant_memories (chat);

CREATE TABLE IF NOT EXISTS assistant_zones (
    chat TEXT PRIMARY KEY NOT NULL,
    zone TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS assistant_tones (
    chat TEXT PRIMARY KEY NOT NULL,
    tone TEXT NOT NULL
);

-- first_at is the first time of a reminder, which the later ones are counted
-- from, and days is what lies between two of them, or 0 for one that does not
-- repeat.
CREATE TABLE IF NOT EXISTS assistant_reminders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    community TEXT NOT NULL,
    person TEXT NOT NULL,
    name TEXT NOT NULL,
    text TEXT NOT NULL,
    days INTEGER NOT NULL,
    zone TEXT NOT NULL,
    first_at INTEGER NOT NULL,
    next_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_reminders_chat ON assistant_reminders (chat);
CREATE INDEX IF NOT EXISTS assistant_reminders_next ON assistant_reminders (next_at);

CREATE TABLE IF NOT EXISTS assistant_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    done INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS assistant_items_chat ON assistant_items (chat);

-- A message is heard until it is in a digest. A row of assistant_batches is a
-- digest that the model is writing: hold is what assistant_spending set aside for
-- it, and upto the last message in it, or 0 when nobody wants it any more.
CREATE TABLE IF NOT EXISTS assistant_digests (
    chat TEXT PRIMARY KEY NOT NULL,
    community TEXT NOT NULL,
    days INTEGER NOT NULL,
    next_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS assistant_heard (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    person TEXT NOT NULL,
    name TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_heard_chat ON assistant_heard (chat, id);
CREATE TABLE IF NOT EXISTS assistant_batches (
    chat TEXT PRIMARY KEY NOT NULL,
    batch TEXT NOT NULL,
    hold INTEGER NOT NULL,
    upto INTEGER NOT NULL,
    at INTEGER NOT NULL
);

-- The people of a chat know that the bot reads along, because it says so when one
-- of them starts it. every is in minutes, quiet_from and quiet_to are hours of the
-- clock of the chat, and spoken counts how often the bot joined in on day, a date
-- there.
CREATE TABLE IF NOT EXISTS assistant_joining (
    chat TEXT PRIMARY KEY NOT NULL,
    community TEXT NOT NULL,
    every INTEGER NOT NULL,
    fewest INTEGER NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    looked_at INTEGER NOT NULL DEFAULT 0,
    day TEXT NOT NULL DEFAULT '',
    spoken INTEGER NOT NULL DEFAULT 0
);
