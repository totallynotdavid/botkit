-- name: ZoneOf :one
SELECT zone FROM assistant_zones WHERE chat = ?;

-- name: SetZone :exec
INSERT OR REPLACE INTO assistant_zones (chat, zone) VALUES (?, ?);

-- name: RemoveZoneOf :exec
DELETE FROM assistant_zones WHERE chat = ?;

-- name: ToneOf :one
SELECT tone FROM assistant_tones WHERE chat = ?;

-- name: AllTones :many
SELECT * FROM assistant_tones ORDER BY chat;

-- name: SetTone :exec
INSERT OR REPLACE INTO assistant_tones (chat, tone) VALUES (?, ?);

-- name: RemoveToneOf :exec
DELETE FROM assistant_tones WHERE chat = ?;
