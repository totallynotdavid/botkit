// Package identity is the module that lets a person link their accounts on
// several services. They prove that they own both: they ask for a code from one
// account and write it to the bot from the other. A link carries no permission
// from one service to another.
package identity

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// codeLength makes codes of 40 random bits, too many to guess one in its
	// lifetime at the rate the bot answers.
	codeLength   = 8
	codeLifetime = 10 * time.Minute

	confirmation = "confirm"
)

type identity struct {
	store *store
	log   *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &identity{store: store, log: host.Log}

	return module.Module{Name: "identity", About: "Links the accounts that a person has on several services.", Commands: feature.commands()}, nil
}

// People tells another module which accounts are one person's.
type People struct {
	store *store
}

// OpenPeople reads the links in the host's database.
func OpenPeople(ctx context.Context, host module.Host) (*People, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return nil, err
	}

	return &People{store: store}, nil
}

// Accounts returns every account of the person that address belongs to, which is
// only address until they link another.
func (p *People) Accounts(ctx context.Context, address messaging.Address) ([]messaging.Address, error) {
	linked, err := p.store.accounts(ctx, address)
	if err != nil {
		return nil, err
	}

	if len(linked) == 0 {
		return []messaging.Address{address}, nil
	}

	addresses := make([]messaging.Address, 0, len(linked))
	for _, each := range linked {
		addresses = append(addresses, each.address)
	}

	return addresses, nil
}

func (i *identity) commands() []module.Command {
	return []module.Command{
		{
			Name:        "link",
			Description: "Link your accounts on several services, in a direct message",
			Place:       module.InDirect,
			Usage:       "link [<code> | confirm]",
			Examples:    []string{"link", "link 7KQ2M4XD", "link confirm"},
			Params:      []messaging.Param{{Name: "code", Description: "The code from your other account, or confirm"}},
			Run:         i.link,
		},
		{
			Name:        "accounts",
			Description: "Show the accounts you linked, in a direct message",
			Place:       module.InDirect,
			Usage:       "accounts",
			Run:         i.list,
		},
		{
			Name:        "unlink",
			Description: "Unlink this account, or another from the list, in a direct message",
			Place:       module.InDirect,
			Usage:       "unlink [number]",
			Examples:    []string{"unlink", "unlink 2"},
			Params:      []messaging.Param{{Name: "number", Description: "The account's number in the list"}},
			Run:         i.unlink,
		},
	}
}

func (i *identity) link(ctx context.Context, req module.Request) error {
	switch {
	case req.Args == "":
		return i.offer(ctx, req)
	case strings.EqualFold(req.Args, confirmation):
		return i.confirm(ctx, req)
	default:
		return i.claim(ctx, req)
	}
}

func (i *identity) offer(ctx context.Context, req module.Request) error {
	code := rand.Text()[:codeLength]

	err := i.store.issue(ctx, author(req), code, req.Message.Time.Add(codeLifetime))
	if err != nil {
		return err
	}

	return req.Reply(ctx, "Write me `%slink %s` from your other account in the next %d minutes. "+
		"Do not give this code to anyone: it is only for your own accounts.",
		req.Prefix, code, int(codeLifetime.Minutes()))
}

// claim names the account that asked for the code, so a person who was handed a
// stranger's code can tell before anything is linked.
func (i *identity) claim(ctx context.Context, req module.Request) error {
	user := req.Message.User

	owner, err := i.store.claim(ctx, user, strings.ToUpper(req.Args), req.Message.Time)
	if err != nil {
		return err
	}

	if owner == nil {
		return messaging.Refuse("That code is wrong or too old. Write me `%slink` from your other account to get one.", req.Prefix)
	}

	if owner.address == user {
		return messaging.Refuse("You asked for that code from this same account. Write it to me from the other one.")
	}

	linked, err := i.store.accounts(ctx, user)
	if err != nil {
		return err
	}

	if slices.ContainsFunc(linked, func(each account) bool { return each.address == owner.address }) {
		return messaging.Refuse("This account and %s are already linked.", owner.name)
	}

	return req.Reply(ctx, "That code is from %s. If that account is yours, write me `%slink %s`. "+
		"If someone gave you the code, do not: they would be taken for you.", owner.name, req.Prefix, confirmation)
}

func (i *identity) confirm(ctx context.Context, req module.Request) error {
	claimant := author(req)

	owner, err := i.store.confirm(ctx, claimant, req.Message.Time)
	if err != nil {
		return err
	}

	if owner == nil {
		return messaging.Refuse("There is nothing to confirm. Write me `%slink <code>` first.", req.Prefix)
	}

	// The accounts are linked even when the notice fails.
	err = req.Chat.SendTo(ctx, owner.chat, fmt.Sprintf(
		"Your account is now linked to %s. If that was not you, write me `%sunlink`.", claimant.name, req.Prefix))
	if err != nil {
		i.log.WarnContext(ctx, "identity: link notice not sent", "to", owner.address, "error", err)
	}

	return req.Reply(ctx, "This account is now linked to %s.", owner.name)
}

func (i *identity) list(ctx context.Context, req module.Request) error {
	linked, err := i.linked(ctx, req)
	if err != nil {
		return err
	}

	var list strings.Builder

	for index, each := range linked {
		fmt.Fprintf(&list, "%d. %s", index+1, each.name)

		if each.address == req.Message.User {
			list.WriteString(" (this one)")
		}

		list.WriteString("\n")
	}

	return req.Reply(ctx, "Your accounts:\n%sUse `%sunlink <number>` to take one out.", list.String(), req.Prefix)
}

func (i *identity) unlink(ctx context.Context, req module.Request) error {
	linked, err := i.linked(ctx, req)
	if err != nil {
		return err
	}

	if req.Args == "" {
		return i.store.unlink(ctx, req.Message.User)
	}

	number, err := strconv.Atoi(req.Args)
	if err != nil || number < 1 || number > len(linked) {
		return messaging.Refuse("That is not a number from `%saccounts`.", req.Prefix)
	}

	return i.store.unlink(ctx, linked[number-1].address)
}

// linked returns the accounts of the author, or refuses when there is only the
// one they write from.
func (i *identity) linked(ctx context.Context, req module.Request) ([]account, error) {
	linked, err := i.store.accounts(ctx, req.Message.User)
	if err != nil {
		return nil, err
	}

	if len(linked) == 0 {
		return nil, messaging.Refuse("This account is not linked to another. Write me `%slink` to start.", req.Prefix)
	}

	return linked, nil
}

func author(req module.Request) account {
	return account{address: req.Message.User, chat: req.Message.Chat, name: req.Message.Account}
}
