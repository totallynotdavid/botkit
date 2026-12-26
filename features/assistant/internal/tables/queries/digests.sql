-- name: DigestOf :one
SELECT * FROM assistant_digests WHERE chat = ?;

-- name: AllDigests :many
SELECT * FROM assistant_digests ORDER BY next_at, chat;

-- DueDigests leaves out a chat whose digest the model is writing.
-- name: DueDigests :many
SELECT * FROM assistant_digests
WHERE next_at <= @now AND chat NOT IN (SELECT chat FROM assistant_batches)
ORDER BY next_at LIMIT @most;

-- name: SetDigest :exec
INSERT OR REPLACE INTO assistant_digests (chat, community, days, next_at) VALUES (?, ?, ?, ?);

-- name: PlanDigest :exec
UPDATE assistant_digests SET next_at = ? WHERE chat = ?;

-- HurryDigest brings the next one forward to that time, and never puts it off.
-- name: HurryDigest :exec
UPDATE assistant_digests SET next_at = @next_at WHERE chat = @chat AND next_at > @next_at;

-- name: MoveDigest :exec
UPDATE assistant_digests SET community = @target WHERE community = @source AND chat = @chat;

-- name: RemoveDigest :exec
DELETE FROM assistant_digests WHERE chat = ?;

-- Hear keeps a message of a chat that has a digest.
-- name: Hear :exec
INSERT INTO assistant_heard (chat, person, name, text, at)
SELECT @chat, @person, @name, @text, @at
WHERE EXISTS (SELECT 1 FROM assistant_digests WHERE chat = @chat);

-- name: HeardIn :many
SELECT * FROM assistant_heard WHERE chat = ? ORDER BY id DESC;

-- name: ForgetHeardUpTo :exec
DELETE FROM assistant_heard WHERE chat = ? AND id <= ?;

-- name: ForgetHeardBefore :exec
DELETE FROM assistant_heard WHERE at < ?;

-- name: ForgetHeardIn :exec
DELETE FROM assistant_heard WHERE chat = ?;

-- name: AllBatches :many
SELECT * FROM assistant_batches;

-- name: AddBatch :exec
INSERT INTO assistant_batches (chat, batch, hold, upto, at) VALUES (?, ?, ?, ?, ?);

-- name: TakeBatch :execrows
DELETE FROM assistant_batches WHERE chat = ? AND batch = ?;

-- AbandonBatch keeps the row of a digest that nobody wants any more, because its
-- cost is still to come.
-- name: AbandonBatch :exec
UPDATE assistant_batches SET upto = 0 WHERE chat = ?;
