-- name: AllReminders :many
SELECT * FROM azumi_reminders ORDER BY next_at, chat, person;

-- name: RemindersOf :many
SELECT * FROM azumi_reminders WHERE chat = ? ORDER BY next_at, person;

-- WaitingReminders leaves out those that run once and have started.
-- name: WaitingReminders :many
SELECT * FROM azumi_reminders WHERE chat = ? AND (every > 0 OR runs = 0) ORDER BY next_at, person;

-- name: DueReminders :many
SELECT * FROM azumi_reminders WHERE next_at <= @now ORDER BY next_at, chat, person LIMIT @most;

-- name: CountReminders :one
SELECT count(*) FROM azumi_reminders;

-- name: SaveReminder :exec
INSERT OR REPLACE INTO azumi_reminders (chat, person, community, is_group, name, task, every, times, runs, next_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- StartReminder plans the next run, if the reminder is still as it was read.
-- name: StartReminder :execrows
UPDATE azumi_reminders SET runs = @runs, next_at = @next_at
WHERE chat = @chat AND person = @person AND next_at = @due AND task = @task;

-- StartLastReminder is StartReminder for the last run.
-- name: StartLastReminder :execrows
DELETE FROM azumi_reminders WHERE chat = @chat AND person = @person AND next_at = @due AND task = @task;

-- name: FinishReminder :exec
DELETE FROM azumi_reminders WHERE chat = ? AND person = ? AND next_at = ?;

-- name: RemoveReminder :execrows
DELETE FROM azumi_reminders WHERE chat = ? AND person = ?;

-- name: ReminderOf :one
SELECT * FROM azumi_reminders WHERE chat = ? AND person = ?;

-- name: HasReminder :one
SELECT count(*) > 0 FROM azumi_reminders WHERE chat = ? AND person = ?;

-- name: MoveReminder :execrows
UPDATE azumi_reminders SET chat = @target, community = @community, is_group = 1 WHERE chat = @source AND person = @person;

-- name: CopyReminder :execrows
INSERT INTO azumi_reminders (chat, community, is_group, person, name, task, every, times, runs, next_at)
SELECT @target, @community, 1, r.person, r.name, r.task, r.every, r.times, r.runs, r.next_at FROM azumi_reminders r
WHERE r.chat = @source AND r.person = @person;

-- name: MoveReminders :exec
UPDATE azumi_reminders SET community = @target WHERE community = @source AND chat = @chat;

-- name: RemoveRemindersOf :exec
DELETE FROM azumi_reminders WHERE chat = ?;
