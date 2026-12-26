-- name: OfferRole :exec
INSERT INTO offered_roles (community, role) VALUES (@community, @role) ON CONFLICT DO NOTHING;

-- name: WithdrawRole :execrows
DELETE FROM offered_roles WHERE community = @community AND role = @role;

-- name: OfferedRoles :many
SELECT role FROM offered_roles WHERE community = @community ORDER BY rowid;
