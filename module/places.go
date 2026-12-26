package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module/internal/tables"
)

// Move is a chat that now belongs to another community. A WhatsApp group is its
// own community until an admin links it to one, and again once it is unlinked.
type Move struct {
	// Chat is the chat that moved. From is Chat when the chat was a community of
	// its own, and then nothing of From is left to anyone else.
	Chat messaging.Address
	From messaging.Address
	To   messaging.Address
}

// places remembers the community of each chat, to notice when it changes.
type places struct {
	db       *sql.DB
	queries  *tables.Queries
	onMove   []func(ctx context.Context, change *sql.Tx, move Move) error
	onDelete []func(ctx context.Context, change *sql.Tx, place messaging.Address) error

	// mu is held during a move or a deletion, so a command waits for the data.
	mu    sync.Mutex
	known map[messaging.Address]messaging.Address
}

// forget drops what is kept about a place that no longer exists. What a deleted
// community keeps about itself stays: its groups go on, and settle gives them
// their copy.
func (p *places) forget(ctx context.Context, place messaging.Address) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	err := Together(ctx, p.db, func(change *sql.Tx) error {
		queries := p.queries.WithTx(change)

		err := errors.Join(queries.RemoveSettingsThatName(ctx, string(place)), queries.RemovePlace(ctx, place))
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

	err := Together(ctx, p.db, func(change *sql.Tx) error { return p.record(ctx, change, chat, community) })
	if err != nil {
		return fmt.Errorf("move %s to community %s: %w", chat, community, err)
	}

	p.known[chat] = community

	return nil
}

func (p *places) record(ctx context.Context, change *sql.Tx, chat, community messaging.Address) error {
	queries := p.queries.WithTx(change)

	last, err := queries.CommunityOf(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		// A chat seen for the first time was a community of its own, if anything.
		last = chat
	} else if err != nil {
		return fmt.Errorf("read its last community: %w", err)
	}

	if last != community {
		err = p.carry(ctx, change, Move{Chat: chat, From: last, To: community})
		if err != nil {
			return err
		}
	}

	err = queries.SetCommunity(ctx, tables.SetCommunityParams{Chat: chat, Community: community})
	if err != nil {
		return fmt.Errorf("save its community: %w", err)
	}

	return nil
}

func (p *places) carry(ctx context.Context, change *sql.Tx, move Move) error {
	err := moveSettings(ctx, p.queries.WithTx(change), move)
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
