-- The accounts of one person share the random value of person. chat is the direct
-- chat of the account with the bot.
CREATE TABLE IF NOT EXISTS linked_accounts (
    address TEXT PRIMARY KEY NOT NULL,
    person TEXT NOT NULL,
    chat TEXT NOT NULL,
    name TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_linked_accounts ON linked_accounts(person);

-- An account has at most one code, which claimed_by, the account that wrote it to
-- the bot, still has to confirm. Times are Unix seconds.
CREATE TABLE IF NOT EXISTS link_codes (
    address TEXT PRIMARY KEY NOT NULL,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    code TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    claimed_by TEXT
);
