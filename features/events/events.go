// Package events is the module that plans events. A community makes one, the
// people of every connected community answer whether they go, and the bot reminds
// those who do. A person who linked their accounts counts once.
//
// It needs posts in the same bot, whose timezone command says what clock a
// community is on.
package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/features/connect"
	"github.com/totallynotdavid/botkit/features/identity"
	"github.com/totallynotdavid/botkit/features/posts"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

const (
	listName = "events"
	number   = "number"

	maxEvents   = 25
	startLayout = "Mon 2006-01-02 15:04"
)

type events struct {
	store   *store
	clock   *posts.Clock
	network *connect.Network
	people  *identity.People
	log     *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	clock, err := posts.OpenClock(ctx, host)
	if err != nil {
		return module.Module{}, fmt.Errorf("open the timezones: %w", err)
	}

	network, err := connect.OpenNetwork(ctx, host)
	if err != nil {
		return module.Module{}, fmt.Errorf("open the connections: %w", err)
	}

	people, err := identity.OpenPeople(ctx, host)
	if err != nil {
		return module.Module{}, fmt.Errorf("open the linked accounts: %w", err)
	}

	feature := &events{store: store, clock: clock, network: network, people: people, log: host.Log}

	return module.Module{
		Commands: feature.commands(),
		OnMove:   follow,
		Jobs:     []module.Job{{Name: "event-reminders", Every: time.Minute, Run: feature.remindDue}},
	}, nil
}

func (e *events) commands() []module.Command {
	which := messaging.Param{Name: number, Description: "The event's number, if there is more than one"}

	return []module.Command{
		{
			Name:        "event",
			Description: "Plan an event, here and in every connected community",
			Usage:       "event <day> <hh:mm> <title>",
			Examples:    []string{"event fri 19:00 Game night", "event 2027-03-06 10:30 Beach cleanup, meet at the pier"},
			Params: []messaging.Param{
				{Name: "day", Description: "today, tomorrow, a weekday such as fri, or a date such as 2027-03-06", Required: true},
				{Name: "time", Description: "Such as 19:00", Required: true},
				{Name: "title", Description: "What it is", Required: true},
			},
			Run: e.plan,
		},
		{
			Name:        listName,
			Description: "List the coming events and how many people go",
			Usage:       listName,
			Run:         e.list,
		},
		{
			Name:        "yes",
			Description: "Say you go to an event",
			Usage:       "yes [<number>]",
			Examples:    []string{"yes", "yes 3"},
			Params:      []messaging.Param{which},
			Run:         e.answering(true),
		},
		{
			Name:        "no",
			Description: "Say you don't go to an event",
			Usage:       "no [<number>]",
			Examples:    []string{"no", "no 3"},
			Params:      []messaging.Param{which},
			Run:         e.answering(false),
		},
		{
			Name:        "cancel",
			Description: "Cancel an event of this community and tell everyone",
			Usage:       "cancel <number>",
			Examples:    []string{"cancel 3"},
			Params:      []messaging.Param{{Name: number, Description: "The event's number", Required: true}},
			Run:         e.cancel,
		},
	}
}

func (e *events) plan(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	day, rest := module.CutWord(req.Args)

	clock, title := module.CutWord(rest)
	if title == "" {
		return req.Incomplete()
	}

	err = module.CheckLength(title)
	if err != nil {
		return err
	}

	zone, err := e.clock.Zone(ctx, req.Message.Community, req.Prefix)
	if err != nil {
		return err //nolint:wrapcheck // the user reads it.
	}

	start, err := parseStart(day, clock, req.Message.Time, zone)
	if err != nil {
		return err
	}

	planned, err := e.store.upcoming(ctx, []messaging.Address{req.Message.Community}, req.Message.Time)
	if err != nil {
		return err
	}

	if len(planned) >= maxEvents {
		return messaging.Refuse("There are already %d events. Cancel one with `%scancel` first.", maxEvents, req.Prefix)
	}

	return e.invite(ctx, req, event{
		community: req.Message.Community, title: title, start: start, remind: reminder(start, req.Message.Time),
	})
}

// invite saves the event before it announces it, since the announcement shows
// the number.
func (e *events) invite(ctx context.Context, req module.Request, made event) error {
	saved, err := e.store.add(ctx, made)
	if err != nil {
		return err
	}

	missed, err := e.network.Announce(ctx, req, fmt.Sprintf(
		"%s\n%s\nAre you going? Write `%syes %d` or `%sno %d` in a chat of this community.",
		made.title, made.when(), req.Prefix, saved, req.Prefix, saved))
	if err != nil {
		// Nobody heard of it, so nobody can answer it.
		return errors.Join(err, e.store.remove(context.WithoutCancel(ctx), saved))
	}

	return req.Reply(ctx, "Event %d is on %s.%s", saved, made.when(), notReached(missed))
}

func (e *events) list(ctx context.Context, req module.Request) error {
	visible, names, err := e.visible(ctx, req)
	if err != nil {
		return err
	}

	if len(visible) == 0 {
		return req.Reply(ctx, "There are no events coming.")
	}

	var list strings.Builder

	for i := range visible {
		entry := &visible[i]

		yes, others, countErr := e.count(ctx, entry.id)
		if countErr != nil {
			return countErr
		}

		fmt.Fprintf(&list, "\n%d. %s: %s", entry.id, entry.when(), module.Preview(entry.title))

		if name := names[entry.community]; name != "" {
			fmt.Fprintf(&list, ", from %s", name)
		}

		fmt.Fprintf(&list, ". %d yes, %d no", yes, others)
	}

	return req.Reply(ctx, "Coming events:%s\nAnswer with `%syes <number>` or `%sno <number>`.",
		list.String(), req.Prefix, req.Prefix)
}

func (e *events) answering(going bool) func(context.Context, module.Request) error {
	return func(ctx context.Context, req module.Request) error {
		visible, _, err := e.visible(ctx, req)
		if err != nil {
			return err
		}

		chosen, err := choose(visible, req)
		if err != nil {
			return err
		}

		member, err := req.Member(ctx, string(req.Message.User))
		if err != nil {
			return err
		}

		return e.store.answer(ctx, answer{
			event: chosen.id, address: req.Message.User, chat: req.Message.Chat, mention: member.Mention, going: going,
			// Who says yes after the reminder knows when it is.
			reminded: !req.Message.Time.Before(chosen.remind),
		})
	}
}

// cancel tells everyone first, so an event never disappears while people still
// expect it.
func (e *events) cancel(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	if req.Args == "" {
		return req.Incomplete()
	}

	own, err := e.store.upcoming(ctx, []messaging.Address{req.Message.Community}, req.Message.Time)
	if err != nil {
		return err
	}

	chosen, err := choose(own, req)
	if err != nil {
		return err
	}

	missed, err := e.network.Announce(ctx, req, fmt.Sprintf("Cancelled: %s\n%s", chosen.title, chosen.when()))
	if err != nil {
		return err //nolint:wrapcheck // the user reads it.
	}

	err = e.store.remove(context.WithoutCancel(ctx), chosen.id)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "Event %d is cancelled.%s", chosen.id, notReached(missed))
}

// visible returns the coming events of the community of req and of those
// connected to it, and the names of the connected ones.
func (e *events) visible(ctx context.Context, req module.Request) ([]event, map[messaging.Address]string, error) {
	connected, err := e.network.Connected(ctx, req.Message.Community)
	if err != nil {
		return nil, nil, fmt.Errorf("find the connected communities: %w", err)
	}

	communities := []messaging.Address{req.Message.Community}
	names := map[messaging.Address]string{}

	for _, other := range connected {
		communities = append(communities, other.Address)
		names[other.Address] = other.Name
	}

	found, err := e.store.upcoming(ctx, communities, req.Message.Time)

	return found, names, err
}

// choose returns the event of found that the user named, or the only one when
// they named none.
func choose(found []event, req module.Request) (event, error) {
	if req.Args == "" && len(found) == 1 {
		return found[0], nil
	}

	if req.Args == "" && len(found) > 1 {
		return event{}, messaging.Refuse("There is more than one event. Add the number from `%s%s`.", req.Prefix, listName)
	}

	for i := range found {
		if strconv.FormatInt(found[i].id, 10) == req.Args {
			return found[i], nil
		}
	}

	if req.Args == "" {
		return event{}, messaging.Refuse("There are no events coming.")
	}

	return event{}, messaging.Refuse("There is no event %s here. See `%s%s`.", module.Preview(req.Args), req.Prefix, listName)
}

// count returns how many people go to an event and how many do not.
func (e *events) count(ctx context.Context, event int64) (yes, others int, err error) {
	answers, err := e.byPerson(ctx, event)
	if err != nil {
		return 0, 0, err
	}

	for i := range answers {
		if answers[i].going {
			yes++
		}
	}

	return yes, len(answers) - yes, nil
}

// byPerson returns the last answer of each person to an event. It looks the
// accounts up each time, so linking two after answering counts too.
func (e *events) byPerson(ctx context.Context, event int64) ([]answer, error) {
	given, err := e.store.answers(ctx, event)
	if err != nil {
		return nil, err
	}

	places := map[messaging.Address]int{}
	answers := make([]answer, 0, len(given))

	for _, latest := range given {
		accounts, err := e.people.Accounts(ctx, latest.address)
		if err != nil {
			return nil, fmt.Errorf("find the accounts of %s: %w", latest.address, err)
		}

		place, answered := places[accounts[0]]
		if answered {
			answers[place] = latest

			continue
		}

		places[accounts[0]] = len(answers)
		answers = append(answers, latest)
	}

	return answers, nil
}

func (e *event) when() string {
	return fmt.Sprintf("%s (%s)", e.start.Format(startLayout), e.start.Location())
}

func notReached(missed []string) string {
	if len(missed) == 0 {
		return ""
	}

	return " I could not tell everyone:\n" + strings.Join(missed, "\n")
}
