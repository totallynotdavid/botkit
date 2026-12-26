-- The groups that Telegram gave another ID.
CREATE TABLE IF NOT EXISTS telegram_supergroups (
    first_id INTEGER PRIMARY KEY,
    current_id INTEGER NOT NULL UNIQUE
) STRICT;

CREATE TABLE IF NOT EXISTS telegram_usernames (
    username TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL
) STRICT;
