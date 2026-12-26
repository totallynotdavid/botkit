-- last_follow_up is when the last reminder was claimed, and last_updated is when the user
-- last wrote.
CREATE TABLE IF NOT EXISTS user_state (
    user_id TEXT PRIMARY KEY,
    current_node TEXT NOT NULL DEFAULT '',
    user_name TEXT NOT NULL DEFAULT '',
    course_interest TEXT NOT NULL DEFAULT '',
    selected_course_id TEXT NOT NULL DEFAULT '',
    last_choice TEXT NOT NULL DEFAULT '',
    follow_up_opt_in BOOLEAN NOT NULL DEFAULT FALSE,
    last_follow_up DATETIME,
    consulted_price BOOLEAN NOT NULL DEFAULT FALSE,
    voucher_path TEXT NOT NULL DEFAULT '',
    requires_human_agent BOOLEAN NOT NULL DEFAULT FALSE,
    last_updated DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_state_updated ON user_state(last_updated);

CREATE TABLE IF NOT EXISTS conversation_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id TEXT NOT NULL,
    timestamp DATETIME NOT NULL,
    direction TEXT NOT NULL CHECK(direction IN ('inbound', 'outbound')),
    message_content TEXT,
    node_id TEXT
);

CREATE INDEX IF NOT EXISTS idx_conversation_user_time ON conversation_history(user_id, timestamp DESC);
