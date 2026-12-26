-- name: AddVisitor :execrows
INSERT INTO latex_user_state (user_id, first_seen) VALUES (@user_id, CURRENT_TIMESTAMP) ON CONFLICT (user_id) DO NOTHING;
