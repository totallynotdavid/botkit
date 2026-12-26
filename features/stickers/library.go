package stickers

import (
	"context"
	"database/sql"
	"errors"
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

// library is the stickers that each community asked the bot to keep. They stay
// until someone removes them.
type library struct {
	store *store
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
	return l.store.names(ctx, shelf)
}

func (l library) find(ctx context.Context, shelf messaging.Address, name string) (messaging.Sticker, error) {
	name, err := named(name)
	if err != nil {
		return messaging.Sticker{}, err
	}

	found, err := l.store.find(ctx, shelf, name)
	if errors.Is(err, sql.ErrNoRows) {
		return messaging.Sticker{}, l.missing(ctx, shelf, name)
	}

	return found, err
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

	isKept, err := l.store.keep(ctx, shelf, msg.User, name, sticker)
	if err != nil {
		return err
	}

	if !isKept {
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

	shelf := shelfOf(req.Message)

	keeper, err := l.store.keeper(ctx, shelf, name)
	if errors.Is(err, sql.ErrNoRows) {
		return l.missing(ctx, shelf, name)
	}

	if err != nil {
		return err
	}

	if req.Message.Group && keeper != req.Message.User {
		err = req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return err
		}
	}

	return l.store.remove(ctx, shelf, name)
}
