-- name: ZoneOf :one
SELECT zone FROM assistant_zones WHERE chat = ?;

-- name: SetZone :exec
INSERT OR REPLACE INTO assistant_zones (chat, zone) VALUES (?, ?);

-- name: RemoveZoneOf :exec
DELETE FROM assistant_zones WHERE chat = ?;
