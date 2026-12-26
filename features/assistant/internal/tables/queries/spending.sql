-- Reserve returns no row once a limit is reached.
-- name: Reserve :one
INSERT INTO assistant_spending (person, community, chat, micros, at)
SELECT @person, @community, @chat, @micros, @at
WHERE (SELECT coalesce(sum(p.micros), 0) FROM assistant_spending p WHERE p.person = @person AND p.at > @day)
      < CAST(@person_limit AS INTEGER)
  AND (SELECT coalesce(sum(c.micros), 0) FROM assistant_spending c WHERE c.community = @community AND c.at > @month)
      < CAST(@community_limit AS INTEGER)
RETURNING id;

-- name: SpentByPerson :one
SELECT CAST(coalesce(sum(micros), 0) AS INTEGER) FROM assistant_spending WHERE person = ? AND at > ?;

-- name: SpentByCommunity :one
SELECT CAST(coalesce(sum(micros), 0) AS INTEGER) FROM assistant_spending WHERE community = ? AND at > ?;

-- name: SpentSince :many
SELECT micros, at FROM assistant_spending WHERE at > ?;

-- name: SpentPerCommunity :many
SELECT community, CAST(sum(micros) AS INTEGER) AS cost, count(*) AS answers FROM assistant_spending
WHERE at > ? GROUP BY community ORDER BY cost DESC;

-- name: SpentPerPerson :many
SELECT person, CAST(max(community) AS TEXT) AS community, CAST(max(chat) AS TEXT) AS chat,
       CAST(sum(micros) AS INTEGER) AS cost, count(*) AS answers
FROM assistant_spending WHERE at > ? GROUP BY person ORDER BY cost DESC;

-- name: Settle :exec
UPDATE assistant_spending SET micros = ? WHERE id = ?;

-- name: MoveSpending :exec
UPDATE assistant_spending SET community = @target WHERE community = @source AND chat = @chat;

-- name: ForgetSpendingBefore :exec
DELETE FROM assistant_spending WHERE at < ?;
