-- Times are Unix seconds. channel is where the task was given. The author is empty
-- for a task another program sent, and done_at is NULL while a task is open.
CREATE TABLE IF NOT EXISTS tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    channel TEXT NOT NULL,
    assignee TEXT NOT NULL,
    assignee_name TEXT NOT NULL,
    author TEXT NOT NULL,
    text TEXT NOT NULL,
    done_at INTEGER
);

CREATE INDEX IF NOT EXISTS idx_tasks_open ON tasks(community) WHERE done_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_tasks_assignee ON tasks(assignee) WHERE done_at IS NULL;

-- The chats where other programs may give tasks.
CREATE TABLE IF NOT EXISTS task_channels (
    channel TEXT PRIMARY KEY NOT NULL,
    community TEXT NOT NULL
);
