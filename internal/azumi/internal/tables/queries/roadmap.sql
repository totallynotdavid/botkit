-- The four lists have the same columns. A vote weighs as much as its supporter has given
-- by now, up to the heaviest.

-- WishesByPoints lists the most wanted first.
-- name: WishesByPoints :many
SELECT i.id, i.title, i.detail, i.state, coalesce(p.name, '') AS proposer, i.created_at,
       count(s.id) AS backers, CAST(coalesce(sum(min(s.weight, CAST(@heaviest AS INTEGER))), 0) AS INTEGER) AS points
FROM azumi_roadmap i
LEFT JOIN azumi_supporters p ON p.id = i.proposer
LEFT JOIN azumi_votes v ON v.item = i.id
LEFT JOIN azumi_supporters s ON s.id = v.supporter
WHERE i.state = @state GROUP BY i.id ORDER BY points DESC, i.id LIMIT @most;

-- WishesBySettled lists the last that came to the state first.
-- name: WishesBySettled :many
SELECT i.id, i.title, i.detail, i.state, coalesce(p.name, '') AS proposer, i.created_at,
       count(s.id) AS backers, CAST(coalesce(sum(min(s.weight, CAST(@heaviest AS INTEGER))), 0) AS INTEGER) AS points
FROM azumi_roadmap i
LEFT JOIN azumi_supporters p ON p.id = i.proposer
LEFT JOIN azumi_votes v ON v.item = i.id
LEFT JOIN azumi_supporters s ON s.id = v.supporter
WHERE i.state = @state GROUP BY i.id ORDER BY i.settled_at DESC, i.id DESC LIMIT @most;

-- WishesBackedBy lists the open items that a supporter backs, the most wanted first.
-- name: WishesBackedBy :many
SELECT i.id, i.title, i.detail, i.state, coalesce(p.name, '') AS proposer, i.created_at,
       count(s.id) AS backers, CAST(coalesce(sum(min(s.weight, CAST(@heaviest AS INTEGER))), 0) AS INTEGER) AS points
FROM azumi_roadmap i
LEFT JOIN azumi_supporters p ON p.id = i.proposer
LEFT JOIN azumi_votes v ON v.item = i.id
LEFT JOIN azumi_supporters s ON s.id = v.supporter
WHERE i.state = 'open' AND i.id IN (SELECT b.item FROM azumi_votes b WHERE b.supporter = @voter)
GROUP BY i.id ORDER BY points DESC, i.id;

-- name: WishWith :many
SELECT i.id, i.title, i.detail, i.state, coalesce(p.name, '') AS proposer, i.created_at,
       count(s.id) AS backers, CAST(coalesce(sum(min(s.weight, CAST(@heaviest AS INTEGER))), 0) AS INTEGER) AS points
FROM azumi_roadmap i
LEFT JOIN azumi_supporters p ON p.id = i.proposer
LEFT JOIN azumi_votes v ON v.item = i.id
LEFT JOIN azumi_supporters s ON s.id = v.supporter
WHERE i.id = @id GROUP BY i.id;

-- AddVote adds nothing for a supporter who backs the most other open items already. It is
-- one statement, so that two votes at once cannot both be the last allowed. It counts a
-- vote for the same item again, which changes nothing.
-- name: AddVote :execrows
INSERT INTO azumi_votes (item, supporter)
SELECT @item, @supporter
WHERE (SELECT count(*) FROM azumi_votes v JOIN azumi_roadmap i ON i.id = v.item
       WHERE v.supporter = @supporter AND i.state = 'open' AND i.id != @item) < CAST(@most AS INTEGER)
ON CONFLICT (item, supporter) DO UPDATE SET item = excluded.item;

-- name: AddWish :exec
INSERT INTO azumi_roadmap (title, detail, state, proposer, created_at) VALUES (?, ?, ?, ?, ?);

-- name: MoveWish :execrows
UPDATE azumi_roadmap SET state = ?, settled_at = ? WHERE id = ?;

-- name: RemoveWish :exec
DELETE FROM azumi_roadmap WHERE id = ?;
