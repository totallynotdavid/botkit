-- name: AllJoined :many
SELECT * FROM assistant_joining ORDER BY chat;

-- name: LongestUnlooked :many
SELECT * FROM assistant_joining ORDER BY looked_at, chat;

-- name: Joins :one
SELECT count(*) > 0 FROM assistant_joining WHERE chat = ?;

-- name: StartJoining :exec
INSERT INTO assistant_joining (chat, community, every, fewest, quiet_from, quiet_to, most)
VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING;

-- name: ChangeJoining :exec
UPDATE assistant_joining SET every = ?, fewest = ?, quiet_from = ?, quiet_to = ?, most = ?, note = ? WHERE chat = ?;

-- name: LookedAt :exec
UPDATE assistant_joining SET looked_at = ? WHERE chat = ?;

-- SpokeOn counts one more on day, or the first of a new day.
-- name: SpokeOn :exec
UPDATE assistant_joining SET spoken = CASE day WHEN @day THEN spoken + 1 ELSE 1 END, day = @day WHERE chat = @chat;

-- name: MoveJoining :exec
UPDATE assistant_joining SET community = @target WHERE community = @source AND chat = @chat;

-- name: EndJoining :exec
DELETE FROM assistant_joining WHERE chat = ?;
