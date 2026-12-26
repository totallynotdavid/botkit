-- name: AllWatches :many
SELECT * FROM azumi_leaderboard ORDER BY chat;

-- name: WatchesOn :many
SELECT * FROM azumi_leaderboard WHERE is_on ORDER BY chat;

-- name: WatchOf :one
SELECT * FROM azumi_leaderboard WHERE chat = ?;

-- name: AddWatch :execrows
INSERT INTO azumi_leaderboard
    (chat, is_on, pattern, quiet_from, quiet_to, most, only_news, picture, language, note, ends, looked)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING;

-- name: ChangeWatch :execrows
UPDATE azumi_leaderboard SET is_on = ?, pattern = ?, quiet_from = ?, quiet_to = ?, most = ?, only_news = ?, picture = ?,
    language = ?, note = ?, ends = ?, looked = ?, problem = ''
WHERE chat = ?;

-- name: ClaimWatch :execrows
UPDATE azumi_leaderboard SET looked = @now WHERE chat = @chat AND looked = @looked AND is_on;

-- name: FinishWatch :exec
UPDATE azumi_leaderboard SET position = ?, votes = ?, gap = ?, day = ?, told = ?, sent = ?, cheers = ?, problem = ''
WHERE chat = ?;

-- name: FailWatch :exec
UPDATE azumi_leaderboard SET problem = ? WHERE chat = ?;

-- name: RemoveWatch :exec
DELETE FROM azumi_leaderboard WHERE chat = ?;
