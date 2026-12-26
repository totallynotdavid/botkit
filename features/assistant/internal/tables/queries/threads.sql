-- name: LastExchangeSince :one
SELECT id FROM assistant_exchanges WHERE chat = ? AND at > ? ORDER BY id DESC LIMIT 1;

-- name: ExchangeOfMessage :one
SELECT exchange FROM assistant_messages WHERE chat = ? AND message = ?;

-- ThreadUpTo is the exchange with that number and the ones before it, oldest first.
-- name: ThreadUpTo :many
WITH RECURSIVE thread(id, parent, depth) AS (
    SELECT e.id, e.parent, 1 FROM assistant_exchanges e WHERE e.id = @last
    UNION ALL
    SELECT e.id, e.parent, depth + 1
    FROM thread JOIN assistant_exchanges e ON e.id = thread.parent
    WHERE depth < CAST(@most AS INTEGER)
)
SELECT x.asker, x.question, x.mime, x.picture, x.used, x.answer, x.at
FROM thread JOIN assistant_exchanges x ON x.id = thread.id ORDER BY x.id;

-- name: AddExchange :one
INSERT INTO assistant_exchanges (chat, parent, asker, question, mime, picture, used, answer, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id;

-- AddMessage replaces, because Telegram counts messages from the start again in a
-- group that it upgrades.
-- name: AddMessage :exec
INSERT OR REPLACE INTO assistant_messages (chat, message, exchange) VALUES (?, ?, ?);

-- name: ForgetExchangesOf :exec
DELETE FROM assistant_exchanges WHERE chat = ?;

-- name: ForgetExchangesBefore :exec
DELETE FROM assistant_exchanges WHERE at < ?;
