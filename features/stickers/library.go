package stickers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// maxKept bounds a community to about 25 MB, at up to 500 KB a sticker.
	maxKept = 50
	maxName = 40
)

const librarySchema = `
CREATE TABLE IF NOT EXISTS stickers (
    community TEXT NOT NULL,
    name TEXT NOT NULL,
    person TEXT NOT NULL,
    animated INTEGER NOT NULL,
    data BLOB NOT NULL,
    PRIMARY KEY (community, name)
);
`

// library is the stickers that each community asked the bot to keep. They stay
// until someone removes them.
type library struct {
	database *sql.DB
}

// shelfOf is whose stickers msg is about. A direct chat has its own.
func shelfOf(msg messaging.Message) messaging.Address {
	if msg.Community != "" {
		return msg.Community
	}

	return msg.Chat
}

// named is how a name is kept, so that "Happy  Cat" finds "happy cat".
func named(name string) (string, error) {
	name = strings.ToLower(strings.Join(strings.Fields(name), " "))

	if name == "" || utf8.RuneCountInString(name) > maxName {
		return "", messaging.Refuse("A sticker needs a name of up to %d characters.", maxName)
	}

	return name, nil
}

func (l library) names(ctx context.Context, shelf messaging.Address) ([]string, error) {
	rows, err := l.database.QueryContext(ctx, `SELECT name FROM stickers WHERE community = ? ORDER BY name`, shelf)
	if err != nil {
		return nil, fmt.Errorf("read the names of the stickers: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var names []string

	for rows.Next() {
		var name string

		err := rows.Scan(&name)
		if err != nil {
			return nil, fmt.Errorf("read the name of a sticker: %w", err)
		}

		names = append(names, name)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the names of the stickers: %w", err)
	}

	return names, nil
}

func (l library) find(ctx context.Context, shelf messaging.Address, name string) (messaging.Sticker, error) {
	var found messaging.Sticker

	name, err := named(name)
	if err != nil {
		return found, err
	}

	err = l.database.QueryRowContext(ctx,
		`SELECT data, animated FROM stickers WHERE community = ? AND name = ?`, shelf, name).Scan(&found.Data, &found.Animated)
	if errors.Is(err, sql.ErrNoRows) {
		return found, l.missing(ctx, shelf, name)
	}

	if err != nil {
		return found, fmt.Errorf("read a sticker: %w", err)
	}

	return found, nil
}

// missing refuses a name that is not kept, and tells which ones are.
func (l library) missing(ctx context.Context, shelf messaging.Address, name string) error {
	names, err := l.names(ctx, shelf)
	if err != nil {
		return err
	}

	if len(names) == 0 {
		return messaging.Refuse("No sticker is kept here yet.")
	}

	return messaging.Refuse("There is no sticker %q. There are: %s.", name, strings.Join(names, ", "))
}

func (l library) keep(ctx context.Context, msg messaging.Message, name string, sticker messaging.Sticker) error {
	shelf := shelfOf(msg)

	names, err := l.names(ctx, shelf)
	if err != nil {
		return err
	}

	if len(names) >= maxKept {
		return messaging.Refuse("There are %d stickers here, which is the most. One has to be removed first.", maxKept)
	}

	kept, err := module.Change(ctx, l.database,
		`INSERT OR IGNORE INTO stickers (community, name, person, animated, data) VALUES (?, ?, ?, ?, ?)`,
		shelf, name, msg.User, sticker.Animated, sticker.Data)
	if err != nil {
		return err
	}

	if !kept {
		return messaging.Refuse("There is already a sticker %q. Choose another name, or remove that one first.", name)
	}

	return nil
}

// remove is for the person who kept the sticker, and for those who manage the
// community.
func (l library) remove(ctx context.Context, req module.Request, name string) error {
	name, err := named(name)
	if err != nil {
		return err
	}

	var keeper messaging.Address

	shelf := shelfOf(req.Message)

	err = l.database.QueryRowContext(ctx,
		`SELECT person FROM stickers WHERE community = ? AND name = ?`, shelf, name).Scan(&keeper)
	if errors.Is(err, sql.ErrNoRows) {
		return l.missing(ctx, shelf, name)
	}

	if err != nil {
		return fmt.Errorf("read who kept a sticker: %w", err)
	}

	if req.Message.Group && keeper != req.Message.User {
		err = req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return err
		}
	}

	return l.drop(ctx, shelf, name)
}

func (l library) drop(ctx context.Context, shelf messaging.Address, name string) error {
	_, err := module.Change(ctx, l.database, `DELETE FROM stickers WHERE community = ? AND name = ?`, shelf, name)

	return err
}

// moveLibrary takes along the stickers of a chat that was a community of its own.
// The other community keeps its sticker when both have one of the same name.
func moveLibrary(ctx context.Context, change *sql.Tx, move module.Move) error {
	if move.From != move.Chat {
		return nil
	}

	_, err := change.ExecContext(ctx,
		`UPDATE OR IGNORE stickers SET community = ? WHERE community = ?`, move.To, move.From)
	if err != nil {
		return fmt.Errorf("move the stickers of a chat: %w", err)
	}

	return dropLibrary(ctx, change, move.From)
}

func dropLibrary(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM stickers WHERE community = ?`, place)
	if err != nil {
		return fmt.Errorf("delete the stickers of a community: %w", err)
	}

	return nil
}
