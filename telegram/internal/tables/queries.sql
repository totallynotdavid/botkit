-- name: Supergroups :many
SELECT * FROM telegram_supergroups;

-- name: AddSupergroup :exec
INSERT INTO telegram_supergroups (first_id, current_id) VALUES (@first_id, @current_id);

-- name: UserCalled :one
SELECT user_id FROM telegram_usernames WHERE username = @username;

-- name: SetUsername :exec
INSERT INTO telegram_usernames (username, user_id) VALUES (@username, @user_id)
ON CONFLICT (username) DO UPDATE SET user_id = excluded.user_id;

-- name: RemoveOldUsernames :exec
DELETE FROM telegram_usernames WHERE user_id = @user_id AND username <> @username;
