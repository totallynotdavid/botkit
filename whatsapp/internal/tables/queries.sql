-- name: AddChannel :exec
INSERT INTO whatsapp_channels (invite) VALUES (@invite) ON CONFLICT DO NOTHING;

-- name: HasChannel :one
SELECT EXISTS (SELECT 1 FROM whatsapp_channels WHERE invite = @invite);

-- name: RemoveChannel :exec
DELETE FROM whatsapp_channels WHERE invite = @invite;

-- name: AddPromise :exec
INSERT INTO whatsapp_promises (chat, user) VALUES (@chat, @user) ON CONFLICT DO NOTHING;

-- name: PromisesTo :many
SELECT chat FROM whatsapp_promises WHERE user = @user AND chat IN (@group_chat, @community_chat);

-- name: RemovePromise :exec
DELETE FROM whatsapp_promises WHERE chat = @chat AND user = @user;

-- name: RemovePromisesIn :exec
DELETE FROM whatsapp_promises WHERE chat = @chat;
