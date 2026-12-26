-- name: IsSummarized :one
SELECT count(*) > 0 FROM azumi_summaries WHERE source = ? AND is_on;

-- name: AllSummaries :many
SELECT * FROM azumi_summaries ORDER BY source, id;

-- name: SummariesOn :many
SELECT * FROM azumi_summaries WHERE is_on ORDER BY id;

-- name: SummaryWith :one
SELECT * FROM azumi_summaries WHERE id = ?;

-- name: AddSummary :exec
INSERT INTO azumi_summaries (source, target, pattern, is_on, upto, since, looked) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: ChangeSummary :exec
UPDATE azumi_summaries SET source = ?, target = ?, pattern = ?, is_on = ?, upto = ?, since = ?, looked = ? WHERE id = ?;

-- name: RemoveSummary :exec
DELETE FROM azumi_summaries WHERE id = ?;

-- name: ClaimSummary :execrows
UPDATE azumi_summaries SET looked = @now WHERE id = @id AND looked = @looked AND is_on;

-- name: FailSummary :exec
UPDATE azumi_summaries SET problem = ? WHERE id = ?;

-- name: FinishSummary :exec
UPDATE azumi_summaries SET upto = @upto, since = @now, sent = @now, problem = '' WHERE id = @id;

-- name: RemoveSummariesOf :exec
DELETE FROM azumi_summaries WHERE source = @chat OR target = @chat;
