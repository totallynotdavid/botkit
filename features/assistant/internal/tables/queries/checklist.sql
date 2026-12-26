-- name: ItemsOf :many
SELECT * FROM assistant_items WHERE chat = ? ORDER BY id;

-- name: AllItems :many
SELECT * FROM assistant_items ORDER BY chat, id;

-- AddItems adds all texts, a JSON array, or none when they pass the most of a list.
-- name: AddItems :execrows
INSERT INTO assistant_items (chat, text)
SELECT @chat, value FROM json_each(CAST(@texts AS TEXT))
WHERE (SELECT count(*) FROM assistant_items WHERE chat = @chat) + json_array_length(CAST(@texts AS TEXT)) <= CAST(@most AS INTEGER)
ORDER BY key;

-- MarkItems takes the numbers as a JSON array.
-- name: MarkItems :execrows
UPDATE assistant_items SET done = @done WHERE chat = @chat AND id IN (SELECT value FROM json_each(CAST(@numbers AS TEXT)));

-- name: RemoveItems :execrows
DELETE FROM assistant_items WHERE chat = @chat AND id IN (SELECT value FROM json_each(CAST(@numbers AS TEXT)));

-- name: RemoveItemsOf :exec
DELETE FROM assistant_items WHERE chat = ?;
