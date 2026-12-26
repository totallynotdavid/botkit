CREATE TABLE IF NOT EXISTS latex_user_state (
    user_id TEXT PRIMARY KEY,
    first_seen DATETIME NOT NULL
);
