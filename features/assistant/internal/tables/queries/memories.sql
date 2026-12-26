-- name: MemoriesOf :many
SELECT * FROM assistant_memories WHERE chat = ? ORDER BY id;

-- name: AllMemories :many
SELECT * FROM assistant_memories ORDER BY id DESC;

-- AddMemory adds nothing to a chat that has the most.
-- name: AddMemory :execrows
INSERT INTO assistant_memories (chat, text, at)
SELECT @chat, @text, @at
WHERE (SELECT count(*) FROM assistant_memories WHERE chat = @chat) < CAST(@most AS INTEGER);

-- name: RemoveMemory :execrows
DELETE FROM assistant_memories WHERE chat = ? AND id = ?;

-- name: RemoveMemoriesOf :exec
DELETE FROM assistant_memories WHERE chat = ?;
