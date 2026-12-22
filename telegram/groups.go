package telegram

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/risinghq/botkit/messaging"
)

// groups remembers the groups that Telegram gave another ID. It does so when it
// makes a group a supergroup. The rest of the bot knows such a group by its
// first address, so what it keeps about the group stays valid.
type groups struct {
	database *sql.DB

	mu sync.Mutex
	// current holds the new ID by the first one, and first the reverse.
	current, first map[int64]int64
}

func openGroups(ctx context.Context, database *sql.DB) (opened *groups, err error) {
	_, err = database.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS telegram_supergroups (
		first_id   INTEGER PRIMARY KEY,
		current_id INTEGER NOT NULL UNIQUE
	) STRICT`)
	if err != nil {
		return nil, fmt.Errorf("create the table of supergroups: %w", err)
	}

	rows, err := database.QueryContext(ctx, `SELECT first_id, current_id FROM telegram_supergroups`)
	if err != nil {
		return nil, fmt.Errorf("read the supergroups: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	opened = &groups{database: database, current: map[int64]int64{}, first: map[int64]int64{}}

	for rows.Next() {
		var first, current int64

		err = rows.Scan(&first, &current)
		if err != nil {
			return nil, fmt.Errorf("read a supergroup: %w", err)
		}

		opened.current[first], opened.first[current] = current, first
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the supergroups: %w", err)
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

	_, err := g.database.ExecContext(ctx,
		`INSERT INTO telegram_supergroups (first_id, current_id) VALUES (?, ?)`, first, current)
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
