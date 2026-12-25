package tickets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// A ticket has no chat while the bot is making it.
const schema = `
CREATE TABLE IF NOT EXISTS tickets_open (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    opener TEXT NOT NULL,
    chat TEXT NOT NULL DEFAULT '',
    claimer TEXT NOT NULL DEFAULT '',
    UNIQUE (community, opener)
);
CREATE TABLE IF NOT EXISTS tickets_lines (
    ticket INTEGER NOT NULL,
    name TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tickets_desks (
    community TEXT PRIMARY KEY,
    role TEXT NOT NULL DEFAULT '',
    log TEXT NOT NULL DEFAULT ''
);
`

type store struct {
	db *sql.DB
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

	return store{db: database}, nil
}

func (s store) write(ctx context.Context, query string, args ...any) (bool, error) {
	changed, err := module.Change(ctx, s.db, query, args...)
	if err != nil {
		return false, fmt.Errorf("write tickets: %w", err)
	}

	return changed, nil
}

// reserve takes the number of a new ticket. It refuses while another command of
// the same member is opening one.
func (s store) reserve(ctx context.Context, community, opener messaging.Address) (int64, error) {
	var number int64

	err := s.db.QueryRowContext(ctx,
		`INSERT OR IGNORE INTO tickets_open (community, opener) VALUES (?, ?) RETURNING id`,
		community, opener).Scan(&number)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, messaging.Refuse("Your ticket is being opened.")
	}

	if err != nil {
		return 0, fmt.Errorf("reserve a ticket: %w", err)
	}

	return number, nil
}

func (s store) place(ctx context.Context, number int64, chat messaging.Address) error {
	_, err := s.write(ctx, `UPDATE tickets_open SET chat = ? WHERE id = ?`, chat, number)

	return err
}

func (s store) drop(ctx context.Context, number int64) error {
	_, err := s.write(ctx, `DELETE FROM tickets_lines WHERE ticket = ?`, number)
	if err != nil {
		return err
	}

	_, err = s.write(ctx, `DELETE FROM tickets_open WHERE id = ?`, number)

	return err
}

func (s store) find(ctx context.Context, where string, args ...any) (ticket, bool, error) {
	var found ticket

	err := s.db.QueryRowContext(ctx,
		`SELECT id, opener, chat, claimer FROM tickets_open WHERE `+where, args...).
		Scan(&found.id, &found.opener, &found.chat, &found.claimer)
	if errors.Is(err, sql.ErrNoRows) {
		return ticket{}, false, nil
	}

	if err != nil {
		return ticket{}, false, fmt.Errorf("read a ticket: %w", err)
	}

	return found, true, nil
}

func (s store) ticketIn(ctx context.Context, chat messaging.Address) (ticket, bool, error) {
	return s.find(ctx, `chat = ?`, chat)
}

func (s store) ticketOf(ctx context.Context, community, opener messaging.Address) (ticket, bool, error) {
	return s.find(ctx, `community = ? AND opener = ? AND chat != ''`, community, opener)
}

// claim reports false when somebody else has the ticket.
func (s store) claim(ctx context.Context, number int64, claimer string) (bool, error) {
	return s.write(ctx, `UPDATE tickets_open SET claimer = ? WHERE id = ? AND claimer = ''`, claimer, number)
}

func (s store) addLine(ctx context.Context, number int64, said line) error {
	_, err := s.write(ctx, `INSERT INTO tickets_lines (ticket, name, text, at) VALUES (?, ?, ?, ?)`,
		number, said.name, said.text, said.at.Unix())

	return err
}

func (s store) lines(ctx context.Context, number int64) ([]line, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name, text, at FROM tickets_lines WHERE ticket = ? ORDER BY rowid`, number)
	if err != nil {
		return nil, fmt.Errorf("read a transcript: %w", err)
	}

	defer func() {
		err := rows.Close()
		if err != nil {
			slog.WarnContext(ctx, "close_transcript", slog.Any("error", err))
		}
	}()

	var said []line

	for rows.Next() {
		var (
			next    line
			seconds int64
		)

		err = rows.Scan(&next.name, &next.text, &seconds)
		if err != nil {
			return nil, fmt.Errorf("read a transcript: %w", err)
		}

		next.at = time.Unix(seconds, 0)
		said = append(said, next)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read a transcript: %w", err)
	}

	return said, nil
}

func (s store) setRole(ctx context.Context, community, role messaging.Address) error {
	_, err := s.write(ctx, `INSERT INTO tickets_desks (community, role) VALUES (?, ?)
		ON CONFLICT (community) DO UPDATE SET role = excluded.role`, community, role)

	return err
}

func (s store) setLog(ctx context.Context, community, log messaging.Address) error {
	_, err := s.write(ctx, `INSERT INTO tickets_desks (community, log) VALUES (?, ?)
		ON CONFLICT (community) DO UPDATE SET log = excluded.log`, community, log)

	return err
}

func (s store) settings(ctx context.Context, community messaging.Address) (settings, error) {
	var chosen settings

	err := s.db.QueryRowContext(ctx, `SELECT role, log FROM tickets_desks WHERE community = ?`, community).
		Scan(&chosen.role, &chosen.log)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return settings{}, fmt.Errorf("read the desk: %w", err)
	}

	return chosen, nil
}

func (s store) move(ctx context.Context, change *sql.Tx, moved module.Move) error {
	if moved.From != moved.Chat {
		return nil
	}

	for _, query := range []string{
		`UPDATE OR IGNORE tickets_open SET community = :target WHERE community = :source`,
		`UPDATE OR IGNORE tickets_desks SET community = :target WHERE community = :source`,
	} {
		_, err := change.ExecContext(ctx, query, moved.Args()...)
		if err != nil {
			return fmt.Errorf("move tickets: %w", err)
		}
	}

	return nil
}

// forget drops what names a place that no longer exists: a community, the chat
// of a ticket, a log or a role.
func (s store) forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	for _, query := range []string{
		`DELETE FROM tickets_lines WHERE ticket IN
			(SELECT id FROM tickets_open WHERE community = :place OR chat = :place)`,
		`DELETE FROM tickets_open WHERE community = :place OR chat = :place`,
		`DELETE FROM tickets_desks WHERE community = :place`,
		`UPDATE tickets_desks SET log = '' WHERE log = :place`,
		`UPDATE tickets_desks SET role = '' WHERE role = :place`,
	} {
		_, err := change.ExecContext(ctx, query, sql.Named("place", place))
		if err != nil {
			return fmt.Errorf("forget tickets: %w", err)
		}
	}

	return nil
}
