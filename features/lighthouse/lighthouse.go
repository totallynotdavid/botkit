// Package lighthouse is the module of a game of hidden roles. Keepers tend a
// light; among them are wreckers, who each night lead one of them onto the
// rocks. By day everyone votes on who to put ashore.
//
// A game lives in memory, so a restart of the bot ends it.
package lighthouse

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	name = "lighthouse"
	// tick is how often a phase that ran out of time is ended.
	tick = 15 * time.Second
)

// table holds the games, one per chat.
type table struct {
	mu    sync.Mutex
	games map[messaging.Address]*game
}

// New is a module.New.
func New(_ context.Context, _ module.Host) (module.Module, error) {
	games := &table{games: map[messaging.Address]*game{}}

	return module.Module{
		Name:     name,
		About:    "Runs a game of hidden roles in a chat.",
		Commands: games.commands(),
		Jobs:     []module.Job{{Name: name, Every: tick, Run: games.expire}},
		OnDelete: games.forget,
	}, nil
}

// seated is the game that user plays in, and their seat. t.mu must be held.
func (t *table) seated(user messaging.Address) (*game, int, bool) {
	for _, played := range t.games {
		if seat, ok := played.seat(user); ok {
			return played, seat, true
		}
	}

	return nil, 0, false
}

// clear drops the games that are over. t.mu must be held.
func (t *table) clear() {
	for chat, played := range t.games {
		if played.phase == over {
			delete(t.games, chat)
		}
	}
}

// expire is the job that ends the phases whose time is up.
func (t *table) expire(ctx context.Context, transport messaging.Transport, now time.Time) error {
	due := map[*messaging.Chat][]note{}

	t.mu.Lock()
	for _, played := range t.games {
		if notes := played.expire(now); len(notes) > 0 {
			place := messaging.Message{Chat: played.chat, Community: played.community, Group: true, Time: now}
			due[messaging.NewUnaskedChat(transport, place)] = notes
		}
	}

	t.clear()
	t.mu.Unlock()

	failures := make([]error, 0, len(due))
	for chat, notes := range due {
		failures = append(failures, deliver(ctx, chat, notes))
	}

	return errors.Join(failures...)
}

func (t *table) forget(_ context.Context, _ *sql.Tx, place messaging.Address) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	delete(t.games, place)

	return nil
}

// leave takes user out of a game that has not started.
func (t *table) leave(chat, user messaging.Address) {
	t.mu.Lock()
	defer t.mu.Unlock()

	played := t.games[chat]
	if played == nil || played.phase != lobby {
		return
	}

	played.players = slices.DeleteFunc(played.players, func(p player) bool { return p.user == user })
	if len(played.players) == 0 {
		delete(t.games, chat)
	}
}
