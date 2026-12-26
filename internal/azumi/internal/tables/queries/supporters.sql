-- AllSupporters has the latest first.
-- name: AllSupporters :many
SELECT * FROM azumi_supporters ORDER BY since DESC, id DESC;

-- name: AllIdentities :many
SELECT * FROM azumi_identities ORDER BY identity;

-- name: SupporterOf :one
SELECT supporter FROM azumi_identities WHERE identity = ?;

-- name: AddSupporter :one
INSERT INTO azumi_supporters (name, via, weight, note, since) VALUES (?, ?, ?, ?, ?) RETURNING id;

-- name: ChangeSupporter :execrows
UPDATE azumi_supporters SET name = ?, weight = ?, note = ? WHERE id = ?;

-- name: RemoveSupporter :exec
DELETE FROM azumi_supporters WHERE id = ?;

-- TieIdentity takes the identity from the supporter who had it.
-- name: TieIdentity :exec
INSERT OR REPLACE INTO azumi_identities (identity, supporter) VALUES (?, ?);

-- name: UntieIdentities :exec
DELETE FROM azumi_identities WHERE supporter = ?;
