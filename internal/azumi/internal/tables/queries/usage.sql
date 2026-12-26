-- name: AddUsage :exec
INSERT INTO azumi_usage (kind, model, input, cached, output, searches, micros, characters, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UsageBetween :one
SELECT count(*) AS calls,
       CAST(coalesce(sum(input), 0) AS INTEGER) AS input,
       CAST(coalesce(sum(cached), 0) AS INTEGER) AS cached,
       CAST(coalesce(sum(output), 0) AS INTEGER) AS output,
       CAST(coalesce(sum(micros), 0) AS INTEGER) AS micros,
       CAST(coalesce(sum(characters), 0) AS INTEGER) AS characters,
       CAST(coalesce(max(at), 0) AS INTEGER) AS last
FROM azumi_usage WHERE at >= @since AND at <= @until;

-- UsageByModel has the dearest first.
-- name: UsageByModel :many
SELECT kind, model, count(*) AS calls,
       CAST(sum(input) AS INTEGER) AS input,
       CAST(sum(cached) AS INTEGER) AS cached,
       CAST(sum(output) AS INTEGER) AS output,
       CAST(sum(micros) AS INTEGER) AS micros,
       CAST(sum(characters) AS INTEGER) AS characters,
       CAST(max(at) AS INTEGER) AS last
FROM azumi_usage GROUP BY kind, model ORDER BY sum(micros) DESC, kind, model;
