-- name: ToneOf :one
SELECT tone FROM tones WHERE chat = ?;

-- name: AllTones :many
SELECT * FROM tones ORDER BY chat;

-- name: SetTone :exec
INSERT OR REPLACE INTO tones (chat, tone) VALUES (?, ?);

-- name: RemoveToneOf :exec
DELETE FROM tones WHERE chat = ?;
