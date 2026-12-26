-- name: RemindersOf :many
SELECT * FROM assistant_reminders WHERE chat = ? ORDER BY next_at, id;

-- name: AllReminders :many
SELECT * FROM assistant_reminders ORDER BY next_at, id;

-- name: DueReminders :many
SELECT * FROM assistant_reminders WHERE next_at <= @now ORDER BY next_at, id;

-- AddReminder adds nothing to a chat that has the most.
-- name: AddReminder :execrows
INSERT INTO assistant_reminders (chat, community, person, name, text, days, zone, first_at, next_at)
SELECT @chat, @community, @person, @name, @text, @days, @zone, @first_at, @first_at
WHERE (SELECT count(*) FROM assistant_reminders WHERE chat = @chat) < CAST(@most AS INTEGER);

-- PutReminderBack restores one that was taken out, under its own number.
-- name: PutReminderBack :exec
INSERT OR REPLACE INTO assistant_reminders (id, chat, community, person, name, text, days, zone, first_at, next_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: PlanReminder :execrows
UPDATE assistant_reminders SET next_at = ? WHERE id = ?;

-- name: TakeReminder :execrows
DELETE FROM assistant_reminders WHERE id = ?;

-- name: RemoveReminder :execrows
DELETE FROM assistant_reminders WHERE chat = ? AND id = ?;

-- name: MoveReminders :exec
UPDATE assistant_reminders SET community = @target WHERE community = @source AND chat = @chat;

-- name: RemoveRemindersOf :exec
DELETE FROM assistant_reminders WHERE chat = ?;
