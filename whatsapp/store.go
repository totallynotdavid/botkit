package whatsapp

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"fmt"

	"go.mau.fi/whatsmeow/types"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/whatsapp/internal/tables"
)

//go:embed internal/tables/schema.sql
var schema string

// made remembers what the bot needs to know about the places it made.
type made struct{ queries *tables.Queries }

func openMade(ctx context.Context, database *sql.DB) (made, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return made{}, fmt.Errorf("create tables for made places: %w", err)
	}

	return made{queries: tables.New(database)}, nil
}

// addChannel takes the channel's invite code, as KeyChannels does.
func (m made) addChannel(ctx context.Context, invite string) error {
	err := m.queries.AddChannel(ctx, invite)
	if err != nil {
		return fmt.Errorf("remember channel %s: %w", invite, err)
	}

	return nil
}

func (m made) hasChannel(ctx context.Context, invite string) (bool, error) {
	found, err := m.queries.HasChannel(ctx, invite)
	if err != nil {
		return false, fmt.Errorf("look up channel %s: %w", invite, err)
	}

	return found, nil
}

func (m made) forgetChannel(ctx context.Context, invite string) error {
	err := m.queries.RemoveChannel(ctx, invite)
	if err != nil {
		return fmt.Errorf("forget channel %s: %w", invite, err)
	}

	return nil
}

func (m made) forgetPromises(ctx context.Context, chat types.JID) error {
	err := m.queries.RemovePromisesIn(ctx, address(chat))
	if err != nil {
		return fmt.Errorf("forget the promises in %s: %w", chat, err)
	}

	return nil
}

func (m made) promise(ctx context.Context, chat types.JID, user messaging.Address) error {
	err := m.queries.AddPromise(ctx, tables.AddPromiseParams{Chat: address(chat), User: user})
	if err != nil {
		return fmt.Errorf("promise %s to be an admin of %s: %w", user, chat, err)
	}

	return nil
}

// promised returns which of the two chats user is to be an admin of.
func (m made) promised(ctx context.Context, user messaging.Address, group, community types.JID) ([]types.JID, error) {
	kept, err := m.queries.PromisesTo(ctx, tables.PromisesToParams{
		User: user, GroupChat: address(group), CommunityChat: address(community),
	})
	if err != nil {
		return nil, fmt.Errorf("look up promises to %s: %w", user, err)
	}

	chats := make([]types.JID, 0, len(kept))

	for _, one := range kept {
		chat, err := parseJID(one)
		if err != nil {
			return nil, fmt.Errorf("read a promise to %s: %w", user, err)
		}

		chats = append(chats, chat)
	}

	return chats, nil
}

func (m made) keep(ctx context.Context, chat types.JID, user messaging.Address) error {
	err := m.queries.RemovePromise(ctx, tables.RemovePromiseParams{Chat: address(chat), User: user})
	if err != nil {
		return fmt.Errorf("forget the promise to %s: %w", user, err)
	}

	return nil
}
