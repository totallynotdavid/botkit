-- name: AddNewcomer :exec
INSERT INTO spam_newcomers (community, user) VALUES (@community, @user)
ON CONFLICT (community, user) DO UPDATE SET kept = 0;

-- name: CountMessage :exec
UPDATE spam_newcomers SET kept = kept + 1 WHERE community = @community AND user = @user AND kept < @most;

-- name: CountNewcomers :one
SELECT count(*) FROM spam_newcomers WHERE community = @community AND user = @user AND kept < @most;

-- name: AddRemoval :exec
INSERT INTO spam_removed (community, user, name, reason, text, at)
VALUES (@community, @user, @name, @reason, substr(CAST(@text AS TEXT), 1, 200), @at);

-- name: CountRemovals :one
SELECT count(*) FROM spam_removed WHERE community = @community AND user = @user AND at > @since;

-- name: LatestRemovals :many
SELECT id, name, reason, text, at FROM spam_removed ORDER BY id DESC LIMIT CAST(@most AS INTEGER);

-- name: Removal :one
SELECT community, text FROM spam_removed WHERE id = @id;

-- name: AddSample :exec
INSERT OR IGNORE INTO spam_samples (community, text) VALUES (@community, @text);

-- name: CountSamples :one
SELECT count(*) FROM spam_samples WHERE community = @community AND text = @text;

-- name: RemoveSample :exec
DELETE FROM spam_samples WHERE community = @community AND text = @text;

-- name: AddWord :exec
INSERT OR IGNORE INTO spam_words (community, word) VALUES (@community, @word);

-- name: RemoveWord :execrows
DELETE FROM spam_words WHERE community = @community AND word = @word;

-- name: WordsOf :many
SELECT word FROM spam_words WHERE community = @community ORDER BY word;

-- name: MoveNewcomers :exec
UPDATE OR IGNORE spam_newcomers SET community = @target WHERE community = @source;

-- name: MoveRemovals :exec
UPDATE spam_removed SET community = @target WHERE community = @source;

-- name: MoveSamples :exec
UPDATE OR IGNORE spam_samples SET community = @target WHERE community = @source;

-- name: MoveWords :exec
UPDATE OR IGNORE spam_words SET community = @target WHERE community = @source;

-- name: ForgetNewcomers :exec
DELETE FROM spam_newcomers WHERE community = @community;

-- name: ForgetRemovals :exec
DELETE FROM spam_removed WHERE community = @community;

-- name: ForgetSamples :exec
DELETE FROM spam_samples WHERE community = @community;

-- name: ForgetWords :exec
DELETE FROM spam_words WHERE community = @community;
