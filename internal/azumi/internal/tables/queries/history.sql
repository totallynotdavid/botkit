-- name: LastExchanges :many
SELECT * FROM azumi_exchanges WHERE chat = @chat ORDER BY id DESC LIMIT @most;

-- name: AddExchange :exec
INSERT INTO azumi_exchanges (chat, asker, question, used, answer, at) VALUES (?, ?, ?, ?, ?, ?);

-- KeepExchanges drops all but the last most of a chat.
-- name: KeepExchanges :exec
DELETE FROM azumi_exchanges WHERE azumi_exchanges.chat = @chat AND azumi_exchanges.id NOT IN (
    SELECT id FROM azumi_exchanges WHERE chat = @chat ORDER BY id DESC LIMIT @most
);

-- name: RemoveExchangesOf :exec
DELETE FROM azumi_exchanges WHERE chat = ?;
