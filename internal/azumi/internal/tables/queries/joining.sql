-- name: JoinsIn :one
SELECT count(*) > 0 FROM azumi_joining WHERE chat = ? AND is_on;

-- name: AllJoining :many
SELECT * FROM azumi_joining ORDER BY chat;

-- JoiningOn lists the group first that the bot looked at longest ago.
-- name: JoiningOn :many
SELECT * FROM azumi_joining WHERE is_on ORDER BY looked, chat;

-- name: AddJoining :execrows
INSERT INTO azumi_joining (chat, is_on, every, fewest, quiet_from, quiet_to, most, note, upto)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING;

-- ChangeJoining takes upto only for a group that was off, and never goes back.
-- name: ChangeJoining :execrows
UPDATE azumi_joining SET upto = CASE WHEN is_on OR upto > @upto THEN upto ELSE @upto END,
    is_on = @is_on, every = @every, fewest = @fewest, quiet_from = @quiet_from, quiet_to = @quiet_to,
    most = @most, note = @note
WHERE chat = @chat;

-- name: ClaimJoining :execrows
UPDATE azumi_joining SET looked = @now WHERE chat = @chat AND looked = @looked AND is_on;

-- name: FinishJoining :exec
UPDATE azumi_joining SET upto = ?, problem = '' WHERE chat = ?;

-- name: FailJoining :exec
UPDATE azumi_joining SET problem = ? WHERE chat = ?;

-- name: RemoveJoining :exec
DELETE FROM azumi_joining WHERE chat = ?;

-- name: LastSayings :many
SELECT * FROM azumi_sayings ORDER BY id DESC LIMIT ?;

-- name: CountSayings :one
SELECT count(*) FROM azumi_sayings WHERE chat = @chat AND at >= @since;

-- name: AddSaying :exec
INSERT INTO azumi_sayings (chat, text, at) VALUES (?, ?, ?);

-- KeepSayings drops all but the last most of a chat.
-- name: KeepSayings :exec
DELETE FROM azumi_sayings WHERE azumi_sayings.chat = @chat AND azumi_sayings.id NOT IN (
    SELECT id FROM azumi_sayings WHERE chat = @chat ORDER BY id DESC LIMIT @most
);

-- name: RemoveSayingsOf :exec
DELETE FROM azumi_sayings WHERE chat = ?;
