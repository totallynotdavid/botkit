-- name: AddTask :one
INSERT INTO tasks (community, channel, assignee, assignee_name, author, text)
VALUES (@community, @channel, @assignee, @assignee_name, @author, @text) RETURNING id;

-- name: RemoveTask :exec
DELETE FROM tasks WHERE id = @id;

-- name: FinishTask :execrows
UPDATE tasks SET done_at = CAST(@now AS INTEGER) WHERE id = @id AND done_at IS NULL;

-- name: TaskWith :many
SELECT * FROM tasks WHERE id = @id;

-- name: OpenTasksIn :many
SELECT * FROM tasks WHERE community = @community AND done_at IS NULL ORDER BY id;

-- name: OpenTasksOf :many
SELECT * FROM tasks
WHERE assignee IN (SELECT value FROM json_each(CAST(@accounts AS TEXT))) AND done_at IS NULL ORDER BY id;

-- name: AcceptIn :exec
INSERT INTO task_channels (channel, community) VALUES (@channel, @community) ON CONFLICT (channel) DO NOTHING;

-- name: RefuseIn :exec
DELETE FROM task_channels WHERE channel = @channel;

-- name: CommunityOf :one
SELECT community FROM task_channels WHERE channel = @channel;

-- A chat that was a community of its own takes everything with it.

-- name: MoveTasks :exec
UPDATE tasks SET community = @target WHERE community = @source AND (channel = @chat OR community = @chat);

-- name: MoveChannels :exec
UPDATE task_channels SET community = @target WHERE community = @source AND (channel = @chat OR community = @chat);
