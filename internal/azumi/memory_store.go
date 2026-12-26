package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// everywhere is the chat of a memory that every chat has.
const everywhere messaging.Address = ""

// memoryStore is the only one that reads and writes the memories.
type memoryStore struct{ tables *tables.Store }

type memory struct {
	id     int64
	chat   messaging.Address
	text   string
	author string
	at     time.Time
}

func memoryFrom(row *tables.Memory) memory {
	return memory{id: row.ID, chat: row.Chat, text: row.Text, author: row.Author, at: time.Unix(row.At, 0)}
}

// all lists the newest first.
func (s memoryStore) all(ctx context.Context) ([]memory, error) {
	rows, err := s.tables.AllMemories(ctx)

	return each(rows, memoryFrom), err
}

// of lists what only chat has.
func (s memoryStore) of(ctx context.Context, chat messaging.Address) ([]memory, error) {
	rows, err := s.tables.MemoriesOf(ctx, chat)

	return each(rows, memoryFrom), err
}

// seenBy lists what chat has, with what every chat has.
func (s memoryStore) seenBy(ctx context.Context, chat messaging.Address) ([]memory, error) {
	rows, err := s.tables.MemoriesSeenBy(ctx, chat)

	return each(rows, memoryFrom), err
}

func (s memoryStore) count(ctx context.Context) (int, error) {
	return whole(s.tables.CountMemories(ctx))
}

// add returns the number of the new memory.
func (s memoryStore) add(ctx context.Context, fact *memory) (int64, error) {
	number, err := s.tables.AddMemory(ctx, tables.AddMemoryParams{
		Chat: fact.chat, Text: fact.text, Author: fact.author, At: fact.at.Unix(),
	})
	if err != nil {
		return 0, fmt.Errorf("save a memory: %w", err)
	}

	return number, nil
}

// removeSeenBy drops a memory that chat can see, so that nobody deletes what another
// chat keeps. It refuses when there is none.
func (s memoryStore) removeSeenBy(ctx context.Context, chat messaging.Address, number int64) (string, error) {
	dropped, err := s.tables.RemoveMemorySeenBy(ctx, tables.RemoveMemorySeenByParams{ID: number, Chat: chat})
	if errors.Is(err, sql.ErrNoRows) {
		return "", messaging.Refuse("You remember nothing with the number %d here.", number)
	}

	return dropped, err
}

func (s memoryStore) remove(ctx context.Context, row string) error {
	return s.tables.RemoveMemory(ctx, rowNumber(row))
}

func (s memoryStore) clear(ctx context.Context, chat messaging.Address) error {
	return s.tables.RemoveMemoriesOf(ctx, chat)
}

func (s memoryStore) clearAll(ctx context.Context) error { return s.tables.RemoveAllMemories(ctx) }

func carryMemory(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	queries, number := tables.New(change), rowNumber(trip.Load)

	if trip.IsCopy {
		return carried(queries.CopyMemory(ctx, tables.CopyMemoryParams{Target: trip.To, Source: trip.From, ID: number}))
	}

	return carried(queries.MoveMemory(ctx, tables.MoveMemoryParams{Target: trip.To, Source: trip.From, ID: number}))
}

func deleteMemories(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).RemoveMemoriesOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("delete the memories of a chat: %w", err)
	}

	return nil
}
