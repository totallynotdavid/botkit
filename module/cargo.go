package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// Cargo is one kind of thing that a module keeps for a chat, such as its
// reminders. The operator can take those things to another chat on the website.
type Cargo struct {
	// Title names the kind, such as "Reminders". It is unique in the bot.
	Title string
	// Stays tells the operator why these things belong to their chat for good. The
	// other fields are then not used.
	Stays string
	// List returns the things of chat.
	List func(ctx context.Context, chat messaging.Address) ([]Load, error)
	// Carry takes one of them to another chat, and refuses what does not fit there. It
	// returns ErrNoLoad when the chat no longer has it.
	Carry func(ctx context.Context, change *sql.Tx, trip Trip) error
	// OnlyMoves is set for what must not be in two chats, such as a key.
	OnlyMoves bool
}

// Load is one thing of a Cargo.
type Load struct {
	// ID tells it from the others of its chat.
	ID    string
	Label string
	// Detail is what else helps to recognize it, such as who wrote it, and At is its
	// time. Both are optional.
	Detail string
	At     time.Time
}

// Trip takes one Load from a chat to another.
type Trip struct {
	Load     string
	From, To messaging.Address
	// Community is that of To.
	Community messaging.Address
	// IsCopy leaves the thing in From too.
	IsCopy bool
}

// ErrNoLoad is what Carry returns for a thing that its chat does not have.
var ErrNoLoad = errors.New("the chat does not have it")

var (
	errNoCargo  = errors.New("no module has this cargo")
	errSameChat = messaging.Refuse("Choose two different chats.")
	errNoChat   = messaging.Refuse("The bot does not know one of these chats.")
	errGone     = messaging.Refuse("It is no longer in that chat.")
	errOnlyMove = messaging.Refuse("It can be moved, but not copied.")
)

// Carrier takes what the modules keep from one chat to another.
type Carrier struct {
	// Cargo is what there is, in the order of the modules.
	Cargo []Cargo

	places *places
}

// CanCarry reports whether there is anything that does not stay.
func (c *Carrier) CanCarry() bool {
	return slices.ContainsFunc(c.Cargo, func(one Cargo) bool { return one.Carry != nil })
}

// Carry makes trip with a thing of the cargo with title. The thing arrives whole or
// stays where it was.
func (c *Carrier) Carry(ctx context.Context, title string, trip Trip) error {
	cargo := c.find(title)

	switch {
	case cargo == nil || cargo.Carry == nil:
		return fmt.Errorf("%w: %q", errNoCargo, title)
	case trip.From == trip.To:
		return errSameChat
	case trip.IsCopy && cargo.OnlyMoves:
		return errOnlyMove
	}

	c.places.mu.Lock()
	defer c.places.mu.Unlock()

	err := Together(ctx, c.places.db, func(change *sql.Tx) error {
		err := findCommunity(ctx, change, &trip)
		if err != nil {
			return err
		}

		return cargo.Carry(ctx, change, trip)
	})
	if errors.Is(err, ErrNoLoad) {
		return errGone
	}

	return err
}

func (c *Carrier) add(built *Module) {
	for _, one := range built.Carries {
		if c.find(one.Title) != nil {
			panic(fmt.Sprintf("module: cargo %q registered twice", one.Title))
		}

		c.Cargo = append(c.Cargo, one)
	}
}

func (c *Carrier) find(title string) *Cargo {
	index := slices.IndexFunc(c.Cargo, func(one Cargo) bool { return one.Title == title })
	if index < 0 {
		return nil
	}

	return &c.Cargo[index]
}

// findCommunity refuses a trip to where the bot has never been.
func findCommunity(ctx context.Context, change *sql.Tx, trip *Trip) error {
	err := change.QueryRowContext(ctx, `SELECT community FROM module_places WHERE chat = ?`, trip.To).Scan(&trip.Community)
	if errors.Is(err, sql.ErrNoRows) {
		return errNoChat
	}

	if err != nil {
		return fmt.Errorf("find the community of a chat: %w", err)
	}

	return nil
}

// CarryRow runs a statement that takes one row to another chat. It returns
// ErrNoLoad when there is no such row.
func CarryRow(ctx context.Context, change *sql.Tx, query string, args ...any) error {
	result, err := change.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("carry a row: %w", err)
	}

	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count the rows carried: %w", err)
	}

	if count == 0 {
		return ErrNoLoad
	}

	return nil
}
