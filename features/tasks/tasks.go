// Package tasks is the module that tells members what they have to do and keeps
// track of it. A member gives a task from the chat, or another program does over
// HTTP. Whoever has the task marks it done from any account they linked.
//
// Add identity so a person can answer from any account.
package tasks

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/features/identity"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	listName = "tasks"
	off      = "off"

	// maxListed keeps a list within one Discord message.
	maxListed = 15
)

type tasks struct {
	store  *store
	people *identity.People
	log    *slog.Logger
	prefix string
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	people, err := identity.OpenPeople(ctx, host)
	if err != nil {
		return module.Module{}, fmt.Errorf("open the linked accounts: %w", err)
	}

	feature := &tasks{store: store, people: people, log: host.Log, prefix: host.Prefix}

	return module.Module{Name: "tasks", About: "Gives members tasks and keeps track of them.", Commands: feature.commands(), Hooks: feature.hooks(), OnMove: follow, OnDelete: refuseIn}, nil
}

func (t *tasks) commands() []module.Command {
	return []module.Command{
		{
			Name:        "task",
			Description: "Give a member something to do",
			Usage:       "task <@member> <what>",
			Examples:    []string{"task @ana Send the invoice to the client"},
			Params: []messaging.Param{
				{Name: "member", Description: "Who has to do it", Kind: messaging.Member, Required: true},
				{Name: "what", Description: "What they have to do", Required: true},
			},
			Run: t.give,
		},
		{
			Name:        listName,
			Description: "List the open tasks, or only yours in a direct message",
			Place:       module.InBoth,
			Usage:       listName,
			Run:         t.list,
		},
		{
			Name:        "done",
			Description: "Mark a task done",
			Place:       module.InBoth,
			Usage:       "done [number]",
			Examples:    []string{"done", "done 12"},
			Params:      []messaging.Param{{Name: "number", Description: "The task's number, when you have several"}},
			Run:         t.finish,
		},
		{
			Name:        "webhook",
			Description: "Let other programs give tasks in this channel",
			Usage:       "webhook [off]",
			Examples:    []string{"webhook", "webhook off"},
			Params:      []messaging.Param{{Name: "state", Description: "off to stop it", Choices: []string{off}}},
			Run:         t.webhook,
		},
	}
}

func (t *tasks) give(ctx context.Context, req module.Request) error {
	ref, text := module.CutWord(req.Args)
	if text == "" {
		return req.Incomplete()
	}

	err := module.CheckLength(text)
	if err != nil {
		return fmt.Errorf("check the text: %w", err)
	}

	member, err := req.Member(ctx, ref)
	if err != nil {
		return fmt.Errorf("choose who does it: %w", err)
	}

	if member.Address != req.Message.User {
		err = req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return fmt.Errorf("give a task to another: %w", err)
		}
	}

	number, err := t.store.add(ctx, &task{
		community: req.Message.Community, channel: req.Message.Chat, author: req.Message.User,
		assignee: member.Address, name: member.Name, text: text,
	})
	if err != nil {
		return err
	}

	return req.Reply(ctx, "%s", t.announcement(number, member.Mention, text))
}

// announcement tells a member about their task.
func (t *tasks) announcement(id int64, mention, text string) string {
	return fmt.Sprintf("%s, task %d is yours: %s\nWrite `%sdone %d` when it is done.", mention, id, text, t.prefix, id)
}

func (t *tasks) list(ctx context.Context, req module.Request) error {
	open, err := t.visible(ctx, req)
	if err != nil {
		return err
	}

	if len(open) == 0 {
		return req.Reply(ctx, "There is nothing to do.")
	}

	var list strings.Builder

	for i := range open[:min(len(open), maxListed)] {
		entry := &open[i]
		fmt.Fprintf(&list, "\n%d. %s: %s", entry.id, entry.name, module.Preview(entry.text))
	}

	if len(open) > maxListed {
		fmt.Fprintf(&list, "\nAnd %d more.", len(open)-maxListed)
	}

	return req.Reply(ctx, "To do:%s", list.String())
}

// visible returns the open tasks the list shows in the chat of the request.
func (t *tasks) visible(ctx context.Context, req module.Request) ([]task, error) {
	if req.Server != nil {
		return t.store.openIn(ctx, req.Message.Community)
	}

	return t.own(ctx, req)
}

// own returns the open tasks of the author's accounts. In a community, only the
// ones given there.
func (t *tasks) own(ctx context.Context, req module.Request) ([]task, error) {
	accounts, err := t.people.Accounts(ctx, req.Message.User)
	if err != nil {
		return nil, fmt.Errorf("find the accounts of %s: %w", req.Message.User, err)
	}

	open, err := t.store.openOf(ctx, accounts)
	if err != nil {
		return nil, err
	}

	if req.Server == nil {
		return open, nil
	}

	return slices.DeleteFunc(open, func(each task) bool { return each.community != req.Message.Community }), nil
}

func (t *tasks) finish(ctx context.Context, req module.Request) error {
	chosen, err := t.choose(ctx, req)
	if err != nil {
		return err
	}

	finished, err := t.store.finish(ctx, chosen.id, req.Message.Time)
	if err != nil {
		return err
	}

	if !finished {
		return messaging.Refuse("Task %d was already done.", chosen.id)
	}

	if req.Message.Chat == chosen.channel {
		return nil
	}

	// The task is done even when its channel cannot be told.
	err = req.Chat.SendTo(ctx, chosen.channel, fmt.Sprintf("%s: task %d is done.", chosen.name, chosen.id))
	if err != nil {
		t.log.WarnContext(ctx, "tasks: channel not told", "task", chosen.id, "channel", chosen.channel, "error", err)
	}

	return nil
}

// choose returns the task the author means, which they may finish.
func (t *tasks) choose(ctx context.Context, req module.Request) (*task, error) {
	if req.Args == "" {
		return t.only(ctx, req)
	}

	number, err := strconv.ParseInt(req.Args, 10, 64)
	if err != nil {
		return nil, req.Incomplete()
	}

	found, err := t.store.find(ctx, number)
	if err != nil {
		return nil, err
	}

	unknown := messaging.Refuse("There is no task %d. See `%s%s`.", number, req.Prefix, listName)

	if len(found) == 0 || (req.Server != nil && found[0].community != req.Message.Community) {
		return nil, unknown
	}

	err = t.mayFinish(ctx, req, &found[0], unknown)
	if err != nil {
		return nil, err
	}

	return &found[0], nil
}

// mayFinish returns nil when the author, by any of their accounts, has the task
// or gave it, or manages the community. A direct message has no manager, and
// answers unknown there, so it tells nobody that the task exists.
func (t *tasks) mayFinish(ctx context.Context, req module.Request, given *task, unknown error) error {
	accounts, err := t.people.Accounts(ctx, req.Message.User)
	if err != nil {
		return fmt.Errorf("find the accounts of %s: %w", req.Message.User, err)
	}

	if slices.Contains(accounts, given.assignee) || slices.Contains(accounts, given.author) {
		return nil
	}

	if req.Server == nil {
		return unknown
	}

	err = req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return fmt.Errorf("finish the task of another: %w", err)
	}

	return nil
}

// only returns the author's one open task, or refuses to guess.
func (t *tasks) only(ctx context.Context, req module.Request) (*task, error) {
	open, err := t.own(ctx, req)
	if err != nil {
		return nil, err
	}

	switch len(open) {
	case 0:
		return nil, messaging.Refuse("You have nothing to do here.")
	case 1:
		return &open[0], nil
	default:
		return nil, messaging.Refuse("You have %d tasks. Say which one: `%sdone %d`. See `%s%s`.",
			len(open), req.Prefix, open[0].id, req.Prefix, listName)
	}
}

// webhook opens the channel it is written in to the programs that hold the
// token, or closes it. The address it shows is no secret.
func (t *tasks) webhook(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return fmt.Errorf("open a channel to programs: %w", err)
	}

	switch strings.ToLower(req.Args) {
	case "":
		err = t.store.accept(ctx, req.Message.Chat, req.Message.Community)
		if err != nil {
			return err
		}

		return req.Reply(ctx, "Other programs can now give tasks here. They send them to the channel `%s`.", req.Message.Chat)
	case off:
		return t.store.refuse(ctx, req.Message.Chat)
	default:
		return req.Incomplete()
	}
}
