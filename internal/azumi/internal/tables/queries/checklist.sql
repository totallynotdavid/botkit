-- ItemsOf lists the open items first.
-- name: ItemsOf :many
SELECT * FROM azumi_items WHERE chat = ? ORDER BY done_at > 0, id;

-- name: OpenItemsOf :many
SELECT * FROM azumi_items WHERE chat = ? AND done_at = 0 ORDER BY id;

-- name: DoneItemsOf :many
SELECT * FROM azumi_items WHERE chat = @chat AND done_at > 0 ORDER BY done_at DESC, id DESC LIMIT @most;

-- name: CountOpenItems :one
SELECT count(*) FROM azumi_items WHERE done_at = 0;

-- AddItems takes the texts as a JSON array, as the others take the numbers.
-- name: AddItems :many
INSERT INTO azumi_items (chat, text)
SELECT @chat, value FROM json_each(CAST(@texts AS TEXT)) ORDER BY key
RETURNING *;

-- name: CompleteItems :many
UPDATE azumi_items SET done_by = @done_by, done_at = @done_at
WHERE chat = @chat AND done_at = 0 AND id IN (SELECT value FROM json_each(CAST(@numbers AS TEXT)))
RETURNING *;

-- name: ReopenItems :many
UPDATE azumi_items SET done_by = '', done_at = 0
WHERE chat = @chat AND done_at > 0 AND id IN (SELECT value FROM json_each(CAST(@numbers AS TEXT)))
RETURNING *;

-- name: RemoveItems :many
DELETE FROM azumi_items WHERE chat = @chat AND id IN (SELECT value FROM json_each(CAST(@numbers AS TEXT)))
RETURNING *;

-- RemoveItemsAndDone also removes all that are done.
-- name: RemoveItemsAndDone :many
DELETE FROM azumi_items
WHERE chat = @chat AND (done_at > 0 OR id IN (SELECT value FROM json_each(CAST(@numbers AS TEXT))))
RETURNING *;

-- name: MoveItem :execrows
UPDATE azumi_items SET chat = @target WHERE chat = @source AND id = @id;

-- name: CopyItem :execrows
INSERT INTO azumi_items (chat, text, done_by, done_at)
SELECT @target, i.text, i.done_by, i.done_at FROM azumi_items i WHERE i.chat = @source AND i.id = @id;

-- name: RemoveItemsOf :exec
DELETE FROM azumi_items WHERE chat = ?;
