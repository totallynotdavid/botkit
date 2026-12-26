-- KeepSticker adds a sticker, or finds it when it is there already. A new name takes the
-- place of the old one, and a new about only that of none.
-- name: KeepSticker :one
INSERT INTO azumi_stickers (digest, chat, name, about, picture, animated, sound, sound_mime, seconds, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (digest) DO UPDATE SET
    name = CASE excluded.name WHEN '' THEN azumi_stickers.name ELSE excluded.name END,
    about = CASE azumi_stickers.about WHEN '' THEN excluded.about ELSE azumi_stickers.about END
RETURNING id, name, about;

-- name: StickerWith :one
SELECT chat, name, about, picture, animated, sound, sound_mime, seconds FROM azumi_stickers WHERE id = ?;

-- NewestStickers leaves out those of except, a JSON array of numbers.
-- name: NewestStickers :many
SELECT id, chat, name, about, sound IS NOT NULL AS has_sound, at FROM azumi_stickers
WHERE id NOT IN (SELECT value FROM json_each(CAST(@except AS TEXT))) ORDER BY id DESC LIMIT @most;

-- name: UnseenStickers :many
SELECT id FROM azumi_stickers WHERE about = '' AND looks < @looks AND look_at <= @now ORDER BY id LIMIT @most;

-- FittingStickers lists the newest whose pictures together have no more than size bytes.
-- name: FittingStickers :many
SELECT id FROM (SELECT id, sum(length(picture)) OVER (ORDER BY id DESC) AS total FROM azumi_stickers)
WHERE total <= CAST(@size AS INTEGER) ORDER BY id DESC LIMIT @most;

-- name: CountStickers :one
SELECT count(*) FROM azumi_stickers;

-- name: LookAtSticker :exec
UPDATE azumi_stickers SET looks = looks + 1, look_at = ? WHERE id = ?;

-- DescribeSticker leaves a name that someone gave.
-- name: DescribeSticker :exec
UPDATE azumi_stickers SET name = CASE WHEN name = '' THEN @name ELSE name END, about = @about WHERE id = @id;

-- name: RenameSticker :execrows
UPDATE azumi_stickers SET name = ? WHERE id = ?;

-- name: ForgetStickerChat :exec
UPDATE azumi_stickers SET chat = '' WHERE chat = ?;

-- name: RemoveSticker :exec
DELETE FROM azumi_stickers WHERE id = ?;
