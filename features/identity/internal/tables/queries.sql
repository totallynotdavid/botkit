-- name: IssueCode :exec
INSERT OR REPLACE INTO link_codes (address, chat, name, code, expires_at)
VALUES (@address, @chat, @name, @code, @expires_at);

-- name: DropClaimsOf :exec
UPDATE link_codes SET claimed_by = NULL WHERE claimed_by = CAST(@claimant AS TEXT);

-- Claiming one's own code leaves nothing to confirm.
-- name: ClaimCode :one
UPDATE link_codes SET claimed_by = nullif(CAST(@claimant AS TEXT), address) WHERE code = @code AND expires_at > @now
RETURNING address, chat, name;

-- name: SpendClaimedCode :one
DELETE FROM link_codes WHERE claimed_by = CAST(@claimant AS TEXT) AND expires_at > @now
RETURNING address, chat, name;

-- name: PersonOf :one
SELECT person FROM linked_accounts WHERE address = @address;

-- name: JoinPersons :exec
UPDATE linked_accounts SET person = @person
WHERE person = (SELECT own.person FROM linked_accounts AS own WHERE own.address = @address);

-- name: SaveAccount :exec
INSERT INTO linked_accounts (address, person, chat, name) VALUES (@address, @person, @chat, @name)
ON CONFLICT (address) DO UPDATE SET chat = excluded.chat, name = excluded.name;

-- name: AccountsWith :many
SELECT address, chat, name FROM linked_accounts
WHERE person = (SELECT own.person FROM linked_accounts AS own WHERE own.address = @address) ORDER BY rowid;

-- name: RemoveAccount :one
DELETE FROM linked_accounts WHERE address = @address RETURNING person;

-- name: RemoveLastAccount :exec
DELETE FROM linked_accounts
WHERE linked_accounts.person = @person
    AND (SELECT count(*) FROM linked_accounts AS own WHERE own.person = @person) = 1;
