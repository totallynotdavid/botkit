-- name: ChatWith :one
SELECT * FROM notion_chats WHERE chat = @chat;

-- name: AllChats :many
SELECT * FROM notion_chats ORDER BY workspace, chat;

-- name: ConnectChat :exec
INSERT INTO notion_chats (chat, workspace, access, refresh) VALUES (@chat, @workspace, @access, @refresh)
ON CONFLICT (chat) DO UPDATE SET workspace = excluded.workspace, access = excluded.access, refresh = excluded.refresh;

-- name: DisconnectChat :exec
DELETE FROM notion_chats WHERE chat = @chat;

-- name: MoveChat :execrows
UPDATE notion_chats SET chat = @target, access = @access, refresh = @refresh WHERE chat = @source;

-- name: RenewKeys :exec
UPDATE notion_chats SET access = @access, refresh = @refresh WHERE chat = @chat AND access = @was;

-- name: AddLink :exec
INSERT INTO notion_links (code, chat, expires) VALUES (@code, @chat, @expires);

-- name: TakeLink :one
DELETE FROM notion_links WHERE code = @code AND expires > @now RETURNING chat;

-- name: ForgetLinksOf :exec
DELETE FROM notion_links WHERE chat = @chat;

-- name: ForgetExpiredLinks :exec
DELETE FROM notion_links WHERE expires <= @now;
