package tickets

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/tickets/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

type store struct {
	queries *tables.Queries
}

type ticket struct {
	id     int64
	opener messaging.Address
	chat   messaging.Address
	// claimer is the name of who took it.
	claimer string
}

type line struct {
	name, text string
	at         time.Time
}

// settings are what a community chose for its desk. Either may be "".
type settings struct {
	role, log messaging.Address
}

func openStore(ctx context.Context, database *sql.DB) (store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return store{}, fmt.Errorf("create ticket tables: %w", err)
	}

	return store{queries: tables.New(database)}, nil
}

// reserve takes the number of a new ticket. It refuses while another command of
// the same member is opening one.
func (s store) reserve(ctx context.Context, community, opener messaging.Address) (int64, error) {
	number, err := s.queries.ReserveTicket(ctx, tables.ReserveTicketParams{Community: community, Opener: opener})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, messaging.Refuse("Your ticket is being opened.")
	}

	if err != nil {
		return 0, fmt.Errorf("reserve a ticket: %w", err)
	}

	return number, nil
}

func (s store) place(ctx context.Context, number int64, chat messaging.Address) error {
	err := s.queries.PlaceTicket(ctx, tables.PlaceTicketParams{Chat: chat, ID: number})
	if err != nil {
		return fmt.Errorf("place a ticket: %w", err)
	}

	return nil
}

func (s store) drop(ctx context.Context, number int64) error {
	err := s.queries.RemoveLinesOf(ctx, number)
	if err != nil {
		return fmt.Errorf("drop a transcript: %w", err)
	}

	err = s.queries.RemoveTicket(ctx, number)
	if err != nil {
		return fmt.Errorf("drop a ticket: %w", err)
	}

	return nil
}

func (s store) ticketIn(ctx context.Context, chat messaging.Address) (ticket, bool, error) {
	return found(s.queries.TicketIn(ctx, chat))
}

func (s store) ticketOf(ctx context.Context, community, opener messaging.Address) (ticket, bool, error) {
	row, err := s.queries.TicketOf(ctx, tables.TicketOfParams{Community: community, Opener: opener})

	return found(tables.TicketInRow(row), err)
}

// found is the ticket of a query, and false when there is none.
func found(row tables.TicketInRow, err error) (ticket, bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return ticket{}, false, nil
	}

	if err != nil {
		return ticket{}, false, fmt.Errorf("read a ticket: %w", err)
	}

	return ticket{id: row.ID, opener: row.Opener, chat: row.Chat, claimer: row.Claimer}, true, nil
}

// claim reports false when somebody else has the ticket.
func (s store) claim(ctx context.Context, number int64, claimer string) (bool, error) {
	count, err := s.queries.ClaimTicket(ctx, tables.ClaimTicketParams{Claimer: claimer, ID: number})
	if err != nil {
		return false, fmt.Errorf("claim a ticket: %w", err)
	}

	return count > 0, nil
}

func (s store) addLine(ctx context.Context, number int64, said line) error {
	err := s.queries.AddLine(ctx,
		tables.AddLineParams{Ticket: number, Name: said.name, Text: said.text, At: said.at.Unix()})
	if err != nil {
		return fmt.Errorf("add to a transcript: %w", err)
	}

	return nil
}

func (s store) lines(ctx context.Context, number int64) ([]line, error) {
	rows, err := s.queries.LinesOf(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("read a transcript: %w", err)
	}

	said := make([]line, 0, len(rows))
	for _, row := range rows {
		said = append(said, line{name: row.Name, text: row.Text, at: time.Unix(row.At, 0)})
	}

	return said, nil
}

func (s store) setRole(ctx context.Context, community, role messaging.Address) error {
	err := s.queries.SetRole(ctx, tables.SetRoleParams{Community: community, Role: role})
	if err != nil {
		return fmt.Errorf("set the role of a desk: %w", err)
	}

	return nil
}

func (s store) setLog(ctx context.Context, community, log messaging.Address) error {
	err := s.queries.SetLog(ctx, tables.SetLogParams{Community: community, Log: log})
	if err != nil {
		return fmt.Errorf("set the log of a desk: %w", err)
	}

	return nil
}

func (s store) settings(ctx context.Context, community messaging.Address) (settings, error) {
	desk, err := s.queries.DeskOf(ctx, community)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return settings{}, fmt.Errorf("read the desk: %w", err)
	}

	return settings{role: desk.Role, log: desk.Log}, nil
}

func (s store) move(ctx context.Context, change *sql.Tx, moved module.Move) error {
	if moved.From != moved.Chat {
		return nil
	}

	queries := s.queries.WithTx(change)

	err := errors.Join(
		queries.MoveTickets(ctx, tables.MoveTicketsParams{Target: moved.To, Source: moved.From}),
		queries.MoveDesk(ctx, tables.MoveDeskParams{Target: moved.To, Source: moved.From}),
	)
	if err != nil {
		return fmt.Errorf("move tickets: %w", err)
	}

	return nil
}

// forget drops what names a place that no longer exists: a community, the chat
// of a ticket, a log or a role.
func (s store) forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	queries := s.queries.WithTx(change)

	err := errors.Join(
		// The lines are found through their tickets, so they go first.
		queries.ForgetLinesAt(ctx, place),
		queries.ForgetTicketsAt(ctx, place),
		queries.ForgetDesk(ctx, place),
		queries.ForgetLog(ctx, place),
		queries.ForgetRole(ctx, place),
	)
	if err != nil {
		return fmt.Errorf("forget tickets: %w", err)
	}

	return nil
}
