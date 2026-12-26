-- name: Quotas :many
SELECT * FROM azumi_quotas;

-- name: QuotaOf :one
SELECT * FROM azumi_quotas WHERE person = ?;

-- name: SetQuota :exec
INSERT OR REPLACE INTO azumi_quotas (person, per_minute, note, updated_at) VALUES (?, ?, ?, ?);

-- name: RemoveQuota :exec
DELETE FROM azumi_quotas WHERE person = ?;

-- CountCall adds a call, unless the person made the most of them after since already. It
-- is one statement, so that two messages at once cannot both be the last allowed.
-- name: CountCall :execrows
INSERT INTO azumi_calls (person, kind, at)
SELECT @person, @kind, @at
WHERE (SELECT count(*) FROM azumi_calls c WHERE c.person = @person AND c.kind = @kind AND c.at > @since) < CAST(@most AS INTEGER);

-- CallBefore is when the person made the call before the newest of them, looking only at
-- those after since.
-- name: CallBefore :one
SELECT at FROM azumi_calls WHERE person = @person AND kind = @kind AND at > @since
ORDER BY at DESC LIMIT 1 OFFSET @newest;

-- name: RemoveCallsUntil :exec
DELETE FROM azumi_calls WHERE at <= ?;
