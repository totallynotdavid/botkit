-- name: NamesIn :many
SELECT name FROM stickers WHERE community = @community ORDER BY name;

-- name: AllStickers :many
SELECT community, name, person FROM stickers ORDER BY community, name;

-- name: FindSticker :one
SELECT data, animated, sound, sound_seconds FROM stickers WHERE community = @community AND name = @name;

-- name: KeeperOf :one
SELECT person FROM stickers WHERE community = @community AND name = @name;

-- name: KeepSticker :execrows
INSERT OR IGNORE INTO stickers (community, name, person, animated, data, sound, sound_seconds)
VALUES (@community, @name, @person, @animated, @data, @sound, @sound_seconds);

-- name: RemoveSticker :exec
DELETE FROM stickers WHERE community = @community AND name = @name;

-- The other community keeps its sticker when both have one of the same name.
-- name: MoveStickers :exec
UPDATE OR IGNORE stickers SET community = @target WHERE community = @source;

-- name: RemoveStickersOf :exec
DELETE FROM stickers WHERE community = @community;
