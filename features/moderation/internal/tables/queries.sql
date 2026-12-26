-- name: AddWarning :exec
INSERT INTO warnings (community, member, moderator, reason, created_at)
VALUES (@community, @member, @moderator, @reason, @created_at);

-- name: RemoveLatestWarning :execrows
DELETE FROM warnings WHERE id = (
    SELECT latest.id FROM warnings AS latest WHERE latest.community = @community AND latest.member = @member
    ORDER BY latest.created_at DESC, latest.id DESC LIMIT 1
);

-- name: WarningsOf :many
SELECT moderator, reason, created_at FROM warnings
WHERE community = @community AND member = @member ORDER BY created_at, id;

-- name: CountWarningsSince :one
SELECT count(*) FROM warnings WHERE community = @community AND member = @member AND created_at >= @since;

-- name: AddEntry :exec
INSERT INTO moderation_log (community, action, outcome, member, moderator, reason, created_at)
VALUES (@community, @action, @outcome, @member, @moderator, @reason, @created_at);

-- name: CountEntriesSince :one
SELECT count(*) FROM moderation_log
WHERE community = @community AND action = @action AND outcome = @outcome AND created_at >= @since;

-- Coming back to a community does not count a warning or an entry twice.

-- name: CopyWarnings :exec
INSERT INTO warnings (community, member, moderator, reason, created_at)
SELECT CAST(@target AS TEXT), moved.member, moved.moderator, moved.reason, moved.created_at FROM warnings AS moved
WHERE moved.community = @source AND NOT EXISTS (
    SELECT 1 FROM warnings AS kept
    WHERE kept.community = CAST(@target AS TEXT) AND kept.member = moved.member AND kept.moderator = moved.moderator
        AND kept.reason = moved.reason AND kept.created_at = moved.created_at)
ORDER BY moved.id;

-- name: RemoveWarningsOf :exec
DELETE FROM warnings WHERE community = @community;

-- name: CopyLog :exec
INSERT INTO moderation_log (community, action, outcome, member, moderator, reason, created_at)
SELECT CAST(@target AS TEXT), moved.action, moved.outcome, moved.member, moved.moderator, moved.reason, moved.created_at
FROM moderation_log AS moved
WHERE moved.community = @source AND NOT EXISTS (
    SELECT 1 FROM moderation_log AS kept
    WHERE kept.community = CAST(@target AS TEXT) AND kept.action = moved.action AND kept.outcome = moved.outcome
        AND kept.member = moved.member AND kept.moderator = moved.moderator
        AND kept.reason = moved.reason AND kept.created_at = moved.created_at)
ORDER BY moved.id;

-- name: RemoveLogOf :exec
DELETE FROM moderation_log WHERE community = @community;
