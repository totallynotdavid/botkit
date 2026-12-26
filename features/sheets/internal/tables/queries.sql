-- name: SheetsOf :many
SELECT name, sheet FROM sheets_connected WHERE chat = @chat ORDER BY name;

-- name: AllSheets :many
SELECT * FROM sheets_connected ORDER BY chat, name;

-- name: ConnectSheet :exec
INSERT INTO sheets_connected (chat, name, sheet) VALUES (@chat, @name, @sheet)
ON CONFLICT (chat, name) DO UPDATE SET sheet = excluded.sheet;

-- name: DisconnectSheet :exec
DELETE FROM sheets_connected WHERE chat = @chat AND name = @name;

-- name: ForgetSheetsOf :exec
DELETE FROM sheets_connected WHERE chat = @chat;
