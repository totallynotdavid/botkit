-- name: AddEvent :one
INSERT INTO events (community, title, zone, starts_at, remind_at)
VALUES (@community, @title, @zone, @starts_at, @remind_at) RETURNING id;

-- name: RemoveEvent :exec
DELETE FROM events WHERE id = @id;

-- name: RemoveEventsBefore :exec
DELETE FROM events WHERE starts_at < @starts_at;

-- name: UpcomingEvents :many
SELECT * FROM events
WHERE starts_at > @now AND community IN (SELECT value FROM json_each(CAST(@communities AS TEXT)))
ORDER BY starts_at, id;

-- name: DueEvents :many
SELECT * FROM events WHERE remind_at <= @now ORDER BY starts_at, id;

-- name: SaveAnswer :exec
INSERT OR REPLACE INTO event_answers (event, address, chat, mention, going, reminded)
VALUES (@event, @address, @chat, @mention, @going, @reminded);

-- name: AnswersTo :many
SELECT * FROM event_answers WHERE event = @event ORDER BY id;

-- name: MarkReminded :execrows
UPDATE event_answers SET reminded = @reminded WHERE id = @id AND reminded <> @reminded;

-- An answer without a chat still counts, but its person gets no reminder.
-- name: ForgetChat :exec
UPDATE event_answers SET chat = '' WHERE chat = @chat;

-- name: MoveEvents :exec
UPDATE events SET community = @target WHERE community = @source;
