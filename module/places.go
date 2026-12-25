package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/risinghq/botkit/messaging"
)

const placesSchema = `
CREATE TABLE IF NOT EXISTS module_places (
    chat TEXT PRIMARY KEY,
    community TEXT NOT NULL
);
`

// Move is a chat that now belongs to another community. A WhatsApp group is its
// own community until an admin links it to one, and again once it is unlinked.
type Move struct {
	// Chat is the chat that moved. From is Chat when the chat was a community of
	// its own, and then nothing of From is left to anyone else.
	Chat messaging.Address
	From messaging.Address
	To   messaging.Address
}

// Args names the fields for a query as :chat, :source and :target.
func (m Move) Args() []any {
	return []any{sql.Named("chat", m.Chat), sql.Named("source", m.From), sql.Named("target", m.To)}
}

// places remembers the community of each chat, to notice when it changes.
type places struct {
	db       *sql.DB
	onMove   []func(ctx context.Context, change *sql.Tx, move Move) error
	onDelete []func(ctx context.Context, change *sql.Tx, place messaging.Address) error

	// mu is held during a move or a deletion, so a command waits for the data.
	mu    sync.Mutex
	known map[messaging.Address]messaging.Address
}

// openPlaces also creates the settings table, because a move carries settings.
func openPlaces(ctx context.Context, database *sql.DB) (*places, error) {
	_, err := database.ExecContext(ctx, placesSchema+settingsSchema)
	if err != nil {
		return nil, fmt.Errorf("create places tables: %w", err)
	}

	return &places{db: database, known: map[messaging.Address]messaging.Address{}}, nil
}

// forget drops what is kept about a place that no longer exists. What a deleted
// community keeps about itself stays: its groups go on, and settle gives them
// their copy.
func (p *places) forget(ctx context.Context, place messaging.Address) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	err := p.change(ctx, func(change *sql.Tx) error {
		_, err := change.ExecContext(ctx, `
		DELETE FROM module_settings WHERE value = :place;

		DELETE FROM module_places WHERE chat = :place`, sql.Named("place", place))
		if err != nil {
			return fmt.Errorf("forget %s: %w", place, err)
		}

		for _, drop := range p.onDelete {
			err = drop(ctx, change, place)
			if err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	delete(p.known, place)

	return nil
}

// change does all of what write does, or nothing. The caller holds mu.
func (p *places) change(ctx context.Context, write func(change *sql.Tx) error) error {
	change, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}

	err = write(change)
	if err != nil {
		return errors.Join(err, change.Rollback())
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// settle makes the data of chat be in community before anyone reads it. An empty
// community means that the service could not tell, and changes nothing.
func (p *places) settle(ctx context.Context, chat, community messaging.Address) error {
	if chat == "" || community == "" {
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.known[chat] == community {
		return nil
	}

	err := p.change(ctx, func(change *sql.Tx) error { return p.record(ctx, change, chat, community) })
	if err != nil {
		return fmt.Errorf("move %s to community %s: %w", chat, community, err)
	}

	p.known[chat] = community

	return nil
}

func (p *places) record(ctx context.Context, change *sql.Tx, chat, community messaging.Address) error {
	// A chat seen for the first time was a community of its own, if anything.
	move := Move{Chat: chat, From: chat, To: community}

	err := change.QueryRowContext(ctx, `SELECT community FROM module_places WHERE chat = ?`, chat).Scan(&move.From)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read its last community: %w", err)
	}

	if move.From != move.To {
		err = p.carry(ctx, change, move)
		if err != nil {
			return err
		}
	}

	_, err = change.ExecContext(ctx, `
		INSERT INTO module_places (chat, community) VALUES (?, ?)
		ON CONFLICT(chat) DO UPDATE SET community = excluded.community`, chat, community)
	if err != nil {
		return fmt.Errorf("save its community: %w", err)
	}

	return nil
}

func (p *places) carry(ctx context.Context, change *sql.Tx, move Move) error {
	err := moveSettings(ctx, change, move)
	if err != nil {
		return err
	}

	for _, carry := range p.onMove {
		err = carry(ctx, change, move)
		if err != nil {
			return err
		}
	}

	return nil
}
