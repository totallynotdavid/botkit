-- name: GithubAccount :one
SELECT * FROM azumi_github;

-- ConnectGithub replaces the account and leaves what the bot may do.
-- name: ConnectGithub :exec
INSERT INTO azumi_github (id, token, hint, login, scopes, since, per_day) VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET token = excluded.token, hint = excluded.hint, login = excluded.login,
    scopes = excluded.scopes, since = excluded.since;

-- name: DisconnectGithub :exec
DELETE FROM azumi_github;

-- name: PermitGithub :exec
UPDATE azumi_github SET owner = ?, only_chosen = ?, may_open = ?, may_comment = ?, may_create = ?, may_commit = ?,
    may_publish = ?, may_be_public = ?, per_day = ?;

-- GithubServes is true everywhere until the operator chooses chats.
-- name: GithubServes :one
SELECT count(*) = 0 FROM azumi_github
WHERE only_chosen AND NOT EXISTS (SELECT 1 FROM azumi_github_chats WHERE chat = ?);

-- name: GithubChats :many
SELECT chat FROM azumi_github_chats ORDER BY chat;

-- name: AddGithubChat :exec
INSERT OR IGNORE INTO azumi_github_chats (chat) VALUES (?);

-- name: RemoveGithubChat :exec
DELETE FROM azumi_github_chats WHERE chat = ?;

-- name: GithubRepositories :many
SELECT * FROM azumi_github_repos ORDER BY name;

-- name: IsGithubRepository :one
SELECT count(*) > 0 FROM azumi_github_repos WHERE name = ?;

-- name: AddGithubRepository :exec
INSERT OR IGNORE INTO azumi_github_repos (name, since) VALUES (?, ?);

-- name: RemoveGithubRepository :exec
DELETE FROM azumi_github_repos WHERE name = ?;

-- ReserveGithubChange logs a change that is not made yet, unless the log has the most of
-- them after since already. It is one statement, so that two at once cannot both be the
-- last allowed.
-- name: ReserveGithubChange :one
INSERT INTO azumi_github_log (at, chat, who, action, repo, detail)
SELECT @at, @chat, @who, @action, @repo, 'not finished'
WHERE (SELECT count(*) FROM azumi_github_log l WHERE l.at > @since) < CAST(@most AS INTEGER)
RETURNING id;

-- name: FinishGithubChange :exec
UPDATE azumi_github_log SET repo = ?, detail = ? WHERE id = ?;

-- name: RemoveGithubChange :exec
DELETE FROM azumi_github_log WHERE id = ?;

-- name: LastGithubChanges :many
SELECT * FROM azumi_github_log ORDER BY id DESC LIMIT ?;

-- name: CountGithubChanges :one
SELECT count(*) FROM azumi_github_log WHERE at > ?;

-- name: ForgetGithubChanges :exec
UPDATE azumi_github_log SET chat = '', who = '' WHERE chat = ?;
