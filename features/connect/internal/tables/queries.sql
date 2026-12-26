-- name: IssueCode :exec
INSERT OR REPLACE INTO connection_codes (community, chat, name, code, expires_at)
VALUES (@community, @chat, @name, @code, @expires_at);

-- Writing one's own code claims nothing.
-- name: ClaimCode :one
UPDATE connection_codes SET
    expires_at = CASE community WHEN CAST(@claimant AS TEXT) THEN expires_at ELSE CAST(@expires AS INTEGER) END,
    claimed_by = nullif(CAST(@claimant AS TEXT), community),
    claimed_chat = CAST(@chat AS TEXT),
    claimed_name = CAST(@name AS TEXT)
WHERE code = @code AND expires_at > @now AND claimed_by IS NULL
RETURNING community, chat, name;

-- name: SpendClaimedCode :one
DELETE FROM connection_codes WHERE community = @community AND claimed_by IS NOT NULL AND expires_at > @now
RETURNING community, chat, name, CAST(claimed_by AS TEXT) AS claimed_by, CAST(claimed_chat AS TEXT) AS claimed_chat,
    CAST(claimed_name AS TEXT) AS claimed_name;

-- Two communities that connect again keep their place in the list.
-- name: Connect :exec
INSERT INTO connected_communities (community, other, chat, name) VALUES (@community, @other, @chat, @name)
ON CONFLICT (community, other) DO UPDATE SET chat = excluded.chat, name = excluded.name;

-- name: ConnectionsOf :many
SELECT other, chat, name FROM connected_communities WHERE community = @community ORDER BY rowid;

-- name: Disconnect :one
DELETE FROM connected_communities WHERE community = @community AND other = @other RETURNING name;

-- A feed that is connected again keeps its place in the list.
-- name: SaveFeed :exec
INSERT INTO connected_feeds (community, feed, name) VALUES (@community, @feed, @name)
ON CONFLICT (community, feed) DO UPDATE SET name = excluded.name;

-- name: RemoveFeed :exec
DELETE FROM connected_feeds WHERE community = @community AND feed = @feed;

-- name: FeedsOf :many
SELECT feed, name FROM connected_feeds WHERE community = @community ORDER BY rowid;

-- name: EndConnectionsOf :exec
DELETE FROM connected_communities WHERE community = @place OR other = @place;

-- Nobody can confirm a code in a chat that is gone.
-- name: EndCodesOf :exec
DELETE FROM connection_codes
WHERE community = @place OR chat = @place OR claimed_by = CAST(@place AS TEXT) OR claimed_chat = CAST(@place AS TEXT);

-- name: EndFeedsOf :exec
DELETE FROM connected_feeds WHERE community = @community;

-- name: EndFeed :exec
DELETE FROM connected_feeds WHERE feed = @feed;
