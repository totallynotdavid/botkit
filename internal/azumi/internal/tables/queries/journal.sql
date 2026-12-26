-- name: AddMessage :exec
INSERT OR IGNORE INTO azumi_journal (chat, community, id, name, for_bot, kind, text, picture, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UnseenPhotos :many
SELECT number, looks, text, picture FROM azumi_journal
WHERE picture IS NOT NULL AND note = '' AND looks < @looks ORDER BY number LIMIT @most;

-- name: UnseenPhotosAfter :many
SELECT number, looks, text, picture FROM azumi_journal
WHERE picture IS NOT NULL AND note = '' AND looks < @looks AND chat = @chat AND number > @number
ORDER BY number DESC LIMIT @most;

-- name: LookAtPhoto :execrows
UPDATE azumi_journal SET looks = looks + 1 WHERE number = ? AND looks = ?;

-- name: DescribePhoto :exec
UPDATE azumi_journal SET note = ? WHERE number = ?;

-- MessagesAfter lists the newest first, without their pictures.
-- name: MessagesAfter :many
SELECT number, community, name, for_bot, kind, text, note, picture IS NOT NULL AS has_picture, at FROM azumi_journal
WHERE chat = @chat AND number > @number ORDER BY number DESC LIMIT @most;

-- TalkAfter counts what people wrote to each other, and finds when the last of it was.
-- name: TalkAfter :one
SELECT count(*) AS messages, CAST(coalesce(max(at), 0) AS INTEGER) AS newest FROM azumi_journal
WHERE chat = @chat AND number > @number AND NOT for_bot;

-- name: LastMessageBefore :one
SELECT CAST(coalesce(max(number), 0) AS INTEGER) FROM azumi_journal WHERE chat = @chat AND at < @before;

-- name: CountMessages :one
SELECT count(*) FROM azumi_journal WHERE chat = ?;

-- name: PictureOf :one
SELECT picture FROM azumi_journal WHERE number = ?;

-- name: MoveMessages :exec
UPDATE azumi_journal SET community = @target WHERE community = @source AND chat = @chat;

-- name: RemoveMessagesBefore :exec
DELETE FROM azumi_journal WHERE at < ?;

-- name: RemoveMessagesOf :exec
DELETE FROM azumi_journal WHERE chat = ?;
