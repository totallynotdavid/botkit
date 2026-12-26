-- name: StateOf :one
SELECT * FROM user_state WHERE user_id = @user_id;

-- A save only ever raises requires_human_agent.
-- name: SaveState :exec
INSERT INTO user_state (user_id, current_node, user_name, course_interest, selected_course_id,
                        last_choice, follow_up_opt_in, last_follow_up, consulted_price,
                        voucher_path, requires_human_agent, last_updated)
VALUES (@user_id, @current_node, @user_name, @course_interest, @selected_course_id,
        @last_choice, @follow_up_opt_in, @last_follow_up, @consulted_price,
        @voucher_path, @requires_human_agent, @last_updated)
ON CONFLICT (user_id) DO UPDATE SET
    current_node = excluded.current_node,
    user_name = excluded.user_name,
    course_interest = excluded.course_interest,
    selected_course_id = excluded.selected_course_id,
    last_choice = excluded.last_choice,
    follow_up_opt_in = excluded.follow_up_opt_in,
    last_follow_up = excluded.last_follow_up,
    consulted_price = excluded.consulted_price,
    voucher_path = excluded.voucher_path,
    requires_human_agent = requires_human_agent OR excluded.requires_human_agent,
    last_updated = excluded.last_updated;

-- name: UsersToFollowUp :many
SELECT user_id FROM user_state
WHERE follow_up_opt_in AND (last_follow_up IS NULL OR last_follow_up <= @cutoff)
ORDER BY last_updated;

-- name: WaitingForAPerson :many
SELECT user_id, user_name, current_node, last_updated
FROM user_state WHERE requires_human_agent ORDER BY last_updated, user_id;

-- name: ClearHandoff :execrows
UPDATE user_state SET requires_human_agent = FALSE WHERE user_id = @user_id AND requires_human_agent;

-- name: AddMessage :exec
INSERT INTO conversation_history (user_id, timestamp, direction, message_content, node_id)
VALUES (@user_id, @timestamp, @direction, @message_content, @node_id);

-- name: CountMessages :one
SELECT COUNT(id) FROM conversation_history WHERE user_id = @user_id;

-- name: LastWords :one
SELECT message_content FROM conversation_history
WHERE user_id = @user_id AND direction = 'inbound' AND TRIM(message_content) <> ''
ORDER BY id DESC LIMIT 1;
