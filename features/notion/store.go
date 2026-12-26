package notion

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/notion/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// connected is the Notion of a chat. The zero value is none.
type connected struct {
	chat messaging.Address
	// workspace is a name from NOTION_TOKENS, or the one that Notion gave.
	workspace string
	// access and refresh are sealed. They are empty when the operator connected the
	// chat.
	access, refresh string
}

type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create the tables of Notion: %w", err)
	}

	for _, column := range []string{"access", "refresh"} {
		err = module.AddColumn(ctx, database, "notion_chats", column, "TEXT NOT NULL DEFAULT ''")
		if err != nil {
			return nil, fmt.Errorf("extend the table of Notion: %w", err)
		}
	}

	return &store{queries: tables.New(database)}, nil
}

// inside is the store within a change that the caller ends.
func (s *store) inside(change *sql.Tx) *store {
	return &store{queries: s.queries.WithTx(change)}
}

func (s *store) find(ctx context.Context, chat messaging.Address) (connected, error) {
	row, err := s.queries.ChatWith(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		return connected{chat: chat}, nil
	}

	if err != nil {
		return connected{}, fmt.Errorf("find the Notion of a chat: %w", err)
	}

	return connectedOf(row), nil
}

func (s *store) all(ctx context.Context) ([]connected, error) {
	rows, err := s.queries.AllChats(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the chats of Notion: %w", err)
	}

	found := make([]connected, 0, len(rows))
	for _, row := range rows {
		found = append(found, connectedOf(row))
	}

	return found, nil
}

func connectedOf(row tables.Chat) connected {
	return connected{chat: row.Chat, workspace: row.Workspace, access: row.Access, refresh: row.Refresh}
}

// put connects a chat, in place of what it was connected to.
func (s *store) put(ctx context.Context, one connected) error {
	err := s.queries.ConnectChat(ctx, tables.ConnectChatParams{
		Chat: one.chat, Workspace: one.workspace, Access: one.access, Refresh: one.refresh,
	})
	if err != nil {
		return fmt.Errorf("connect a chat to Notion: %w", err)
	}

	return nil
}

func (s *store) drop(ctx context.Context, chat messaging.Address) error {
	err := s.queries.DisconnectChat(ctx, chat)
	if err != nil {
		return fmt.Errorf("disconnect a chat from Notion: %w", err)
	}

	return nil
}

// move gives the connection of source to the chat of moved, with the keys sealed
// for that one.
func (s *store) move(ctx context.Context, source messaging.Address, moved connected) error {
	count, err := s.queries.MoveChat(ctx, tables.MoveChatParams{
		Target: moved.chat, Access: moved.access, Refresh: moved.refresh, Source: source,
	})
	if err != nil {
		return fmt.Errorf("move the Notion of a chat: %w", err)
	}

	if count == 0 {
		return module.ErrNoLoad
	}

	return nil
}

// replace keeps the new keys of a chat, unless somebody disconnected it or
// connected it anew since old was read.
func (s *store) replace(ctx context.Context, old, renewed connected) error {
	err := s.queries.RenewKeys(ctx, tables.RenewKeysParams{
		Access: renewed.access, Refresh: renewed.refresh, Chat: old.chat, Was: old.access,
	})
	if err != nil {
		return fmt.Errorf("keep the new key of a chat: %w", err)
	}

	return nil
}

// addLink keeps the hash of a code that connects chat, and forgets the codes that
// expired.
func (s *store) addLink(ctx context.Context, hash string, chat messaging.Address, now, expires time.Time) error {
	err := s.queries.ForgetExpiredLinks(ctx, now.Unix())
	if err != nil {
		return fmt.Errorf("forget the old links to Notion: %w", err)
	}

	err = s.queries.AddLink(ctx, tables.AddLinkParams{Code: hash, Chat: chat, Expires: expires.Unix()})
	if err != nil {
		return fmt.Errorf("keep a link to Notion: %w", err)
	}

	return nil
}

// takeLink is the chat of a link, which then no longer works. It fails with
// sql.ErrNoRows when the link was used or has expired.
func (s *store) takeLink(ctx context.Context, hash string, now time.Time) (messaging.Address, error) {
	chat, err := s.queries.TakeLink(ctx, tables.TakeLinkParams{Code: hash, Now: now.Unix()})
	if err != nil {
		return "", fmt.Errorf("find the chat of a link to Notion: %w", err)
	}

	return chat, nil
}

func (s *store) forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	queries := s.queries.WithTx(change)

	err := errors.Join(queries.DisconnectChat(ctx, place), queries.ForgetLinksOf(ctx, place))
	if err != nil {
		return fmt.Errorf("forget the Notion of a chat: %w", err)
	}

	return nil
}
