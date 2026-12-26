-- name: AllRules :many
SELECT * FROM azumi_removals ORDER BY chat;

-- name: RulesOf :one
SELECT * FROM azumi_removals WHERE chat = ?;

-- name: AddRules :execrows
INSERT INTO azumi_removals (chat, is_on, on_request, on_own, warns_first, warn_hours, most, note)
VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING;

-- name: ChangeRules :execrows
UPDATE azumi_removals SET is_on = ?, on_request = ?, on_own = ?, warns_first = ?, warn_hours = ?, most = ?, note = ?
WHERE chat = ?;

-- name: RemoveRules :exec
DELETE FROM azumi_removals WHERE chat = ?;

-- name: LogRemoval :exec
INSERT INTO azumi_removal_log (chat, person, name, asked_by, outcome, why, at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: LastRemovals :many
SELECT * FROM azumi_removal_log ORDER BY id DESC LIMIT ?;

-- CountRemovals counts an outcome after since for a person, or for anyone with ''.
-- name: CountRemovals :one
SELECT count(*) FROM azumi_removal_log
WHERE chat = @chat AND outcome = @outcome AND at > @since AND (person = @person OR @person = '');

-- name: RemoveRemovalsOf :exec
DELETE FROM azumi_removal_log WHERE chat = ?;
