package telegram

import (
	"context"
	"fmt"
	"sync"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/telegram/internal/tables"
)

// groups remembers the groups that Telegram gave another ID. It does so when it
// makes a group a supergroup. The rest of the bot knows such a group by its
// first address, so what it keeps about the group stays valid.
type groups struct {
	queries *tables.Queries

	mu sync.Mutex
	// current holds the new ID by the first one, and first the reverse.
	current, first map[int64]int64
}

func openGroups(ctx context.Context, queries *tables.Queries) (*groups, error) {
	upgraded, err := queries.Supergroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the supergroups: %w", err)
	}

	opened := &groups{queries: queries, current: map[int64]int64{}, first: map[int64]int64{}}
	for _, group := range upgraded {
		opened.current[group.FirstID], opened.first[group.CurrentID] = group.CurrentID, group.FirstID
	}

	return opened, nil
}

// upgrade records that the group first now has the ID current. Telegram says so
// twice, once in each of them.
func (g *groups) upgrade(ctx context.Context, first, current int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.current[first] == current {
		return nil
	}

	err := g.queries.AddSupergroup(ctx, tables.AddSupergroupParams{FirstID: first, CurrentID: current})
	if err != nil {
		return fmt.Errorf("save that group %d became %d: %w", first, current, err)
	}

	g.current[first], g.first[current] = current, first

	return nil
}

// address returns the address the bot knows a chat by.
func (g *groups) address(spot place) messaging.Address {
	g.mu.Lock()
	defer g.mu.Unlock()

	if first, ok := g.first[spot.chat]; ok {
		spot.chat = first
	}

	return spot.address()
}

// find returns where Telegram now has the chat at addr.
func (g *groups) find(addr messaging.Address) (place, error) {
	spot, err := parsePlace(addr)
	if err != nil {
		return place{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if current, ok := g.current[spot.chat]; ok {
		spot.chat = current
	}

	return spot, nil
}
