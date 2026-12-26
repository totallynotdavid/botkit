-- name: ZoneOf :one
SELECT zone FROM post_zones WHERE community = @community;

-- name: SetZone :exec
INSERT INTO post_zones (community, zone) VALUES (@community, @zone)
ON CONFLICT (community) DO UPDATE SET zone = excluded.zone;

-- name: AddPost :one
INSERT INTO posts (community, channel, place, schedule, text, author, next_at)
VALUES (@community, @channel, @place, @schedule, @text, @author, @next_at) RETURNING id;

-- name: RemovePost :execrows
DELETE FROM posts WHERE community = @community AND id = @id;

-- name: PostsOf :many
SELECT * FROM posts WHERE community = @community ORDER BY id;

-- name: DuePosts :many
SELECT * FROM posts WHERE next_at <= @now ORDER BY next_at, id;

-- name: PlanPost :exec
UPDATE posts SET next_at = @next_at WHERE id = @id;

-- name: PlanPostOnce :execrows
UPDATE posts SET next_at = @next_at WHERE id = @id AND next_at = @was;

-- name: RemovePostsTo :exec
DELETE FROM posts WHERE channel = @channel;

-- A chat that was a community of its own takes every post with it.
-- name: MovePosts :exec
UPDATE posts SET community = @target WHERE community = @source AND (channel = @chat OR community = @chat);

-- The target keeps its own clock if it set one.
-- name: CopyZone :exec
INSERT OR IGNORE INTO post_zones (community, zone)
SELECT CAST(@target AS TEXT), kept.zone FROM post_zones AS kept WHERE kept.community = @source;

-- name: RemoveZoneOf :exec
DELETE FROM post_zones WHERE community = @community;
