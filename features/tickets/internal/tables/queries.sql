-- name: ReserveTicket :one
INSERT OR IGNORE INTO tickets_open (community, opener) VALUES (@community, @opener) RETURNING id;

-- name: PlaceTicket :exec
UPDATE tickets_open SET chat = @chat WHERE id = @id;

-- name: RemoveTicket :exec
DELETE FROM tickets_open WHERE id = @id;

-- name: TicketIn :one
SELECT id, opener, chat, claimer FROM tickets_open WHERE chat = @chat;

-- name: TicketOf :one
SELECT id, opener, chat, claimer FROM tickets_open WHERE community = @community AND opener = @opener AND chat <> '';

-- name: ClaimTicket :execrows
UPDATE tickets_open SET claimer = @claimer WHERE id = @id AND claimer = '';

-- name: AddLine :exec
INSERT INTO tickets_lines (ticket, name, text, at) VALUES (@ticket, @name, @text, @at);

-- name: LinesOf :many
SELECT name, text, at FROM tickets_lines WHERE ticket = @ticket ORDER BY rowid;

-- name: RemoveLinesOf :exec
DELETE FROM tickets_lines WHERE ticket = @ticket;

-- name: SetRole :exec
INSERT INTO tickets_desks (community, role) VALUES (@community, @role)
ON CONFLICT (community) DO UPDATE SET role = excluded.role;

-- name: SetLog :exec
INSERT INTO tickets_desks (community, log) VALUES (@community, @log)
ON CONFLICT (community) DO UPDATE SET log = excluded.log;

-- name: DeskOf :one
SELECT role, log FROM tickets_desks WHERE community = @community;

-- name: MoveTickets :exec
UPDATE OR IGNORE tickets_open SET community = @target WHERE community = @source;

-- name: MoveDesk :exec
UPDATE OR IGNORE tickets_desks SET community = @target WHERE community = @source;

-- name: ForgetLinesAt :exec
DELETE FROM tickets_lines WHERE ticket IN (SELECT id FROM tickets_open WHERE community = @place OR chat = @place);

-- name: ForgetTicketsAt :exec
DELETE FROM tickets_open WHERE community = @place OR chat = @place;

-- name: ForgetDesk :exec
DELETE FROM tickets_desks WHERE community = @community;

-- name: ForgetLog :exec
UPDATE tickets_desks SET log = '' WHERE log = @log;

-- name: ForgetRole :exec
UPDATE tickets_desks SET role = '' WHERE role = @role;
