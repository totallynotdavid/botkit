// Package posts is the module that sends messages every day or every week.
package posts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // for a host without the timezone database.

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	listName = "posts"

	maxPosts = 25
	// lateness is how long after its time a post is still worth sending, when the
	// bot was down or the service refused it.
	lateness = 15 * time.Minute

	nextLayout = "Mon 2006-01-02 15:04"
)

type posts struct {
	store *store
	log   *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &posts{store: store, log: host.Log}

	return module.Module{
		Name:     "posts",
		About:    "Posts messages at the times that managers choose.",
		Commands: feature.commands(),
		OnMove:   follow,
		OnDelete: unplan,
		// A post's time has no seconds, so once a minute is enough.
		Jobs: []module.Job{{Name: "scheduled-posts", Every: time.Minute, Run: feature.sendDue}},
	}, nil
}

func (p *posts) commands() []module.Command {
	return []module.Command{
		{
			Name:        "post",
			Description: "Post a message every day or every week",
			Usage:       "post <daily | weekly <day>> <hh:mm> <#channel | here | announcements | link> <text>",
			Examples: []string{
				"post daily 09:00 here Good morning!", "post weekly fri 18:00 announcements Game night in an hour",
			},
			Params: []messaging.Param{
				{Name: "every", Description: "How often", Required: true, Choices: []string{daily, weekly}},
				{Name: "day", Description: "The day of a weekly post", Choices: weekdays()},
				{Name: "time", Description: "Such as 18:00", Required: true},
				{Name: "channel", Description: "Where to post", Kind: messaging.Channel, Required: true},
				{Name: "text", Description: "What to post", Required: true},
			},
			Run: p.plan,
		},
		{
			Name:        listName,
			Description: "List the scheduled posts",
			Usage:       listName,
			Examples:    []string{listName},
			Run:         p.list,
		},
		{
			Name:        "unpost",
			Description: "Remove a scheduled post",
			Usage:       "unpost <number>",
			Examples:    []string{"unpost 3"},
			Params:      []messaging.Param{{Name: "number", Description: "The post's number in the list", Required: true}},
			Run:         p.remove,
		},
		{
			Name:        "timezone",
			Description: "Show or set the timezone of this community",
			Usage:       "timezone [Area/City]",
			Examples:    []string{"timezone", "timezone America/Lima"},
			Params:      []messaging.Param{{Name: "zone", Description: "Such as America/Lima"}},
			Run:         p.timezone,
		},
	}
}

func (p *posts) plan(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	if req.Args == "" {
		return req.Incomplete()
	}

	plan, rest, err := parseSchedule(req.Args)
	if err != nil {
		return err
	}

	ref, text := module.CutWord(rest)
	if text == "" {
		return req.Incomplete()
	}

	err = module.CheckLength(text)
	if err != nil {
		return err
	}

	channel, err := req.Feed(ctx, ref)
	if err != nil {
		return err
	}

	planned := post{
		community: req.Message.Community, channel: channel.Address, plan: plan, text: text, author: req.Message.User,
	}
	if channel.Address != req.Message.Chat {
		planned.place = channel.Mention
	}

	return p.add(ctx, req, planned)
}

func (p *posts) add(ctx context.Context, req module.Request, planned post) error {
	existing, err := p.store.posts(ctx, planned.community)
	if err != nil {
		return err
	}

	if len(existing) >= maxPosts {
		return messaging.Refuse("There are already %d scheduled posts. Remove one with `%sunpost` first.", maxPosts, req.Prefix)
	}

	zone, err := p.store.zone(ctx, planned.community)
	if err != nil {
		return err
	}

	planned.next = planned.plan.next(req.Message.Time, zone)

	number, err := p.store.add(ctx, planned)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "Post %d goes to %s. Next: %s (%s).",
		number, planned.placeFrom(req.Message.Chat), planned.next.In(zone).Format(nextLayout), zone)
}

func (p *posts) list(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	planned, err := p.store.posts(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	zone, err := p.store.zone(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	if len(planned) == 0 {
		return req.Reply(ctx, "There are no scheduled posts.")
	}

	var list strings.Builder

	for i := range planned {
		entry := &planned[i]
		fmt.Fprintf(&list, "\n%d. %s to %s, next %s: %s", entry.id, entry.plan, entry.placeFrom(req.Message.Chat),
			entry.next.In(zone).Format(nextLayout), module.Preview(entry.text))
	}

	return req.Reply(ctx, "Scheduled posts (%s):%s", zone, list.String())
}

func (p *posts) remove(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	number, err := strconv.ParseInt(req.Args, 10, 64)
	if err != nil {
		return req.Incomplete()
	}

	removed, err := p.store.remove(ctx, req.Message.Community, number)
	if err != nil {
		return err
	}

	if !removed {
		return messaging.Refuse("There is no post %d. See `%sposts`.", number, req.Prefix)
	}

	return nil
}

func (p *posts) timezone(ctx context.Context, req module.Request) error {
	if req.Args == "" {
		zone, err := p.store.zone(ctx, req.Message.Community)
		if err != nil {
			return err
		}

		return req.Reply(ctx, "The timezone here is %s, where it is %s.",
			zone, req.Message.Time.In(zone).Format(clockLayout))
	}

	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	zone, err := time.LoadLocation(req.Args)
	if err != nil || zone == time.Local { //nolint:gosmopolitan // it refuses "Local", the clock of the bot's host.
		return messaging.Refuse("I don't know the timezone %q. Use a name like America/Lima or Europe/Madrid.", req.Args)
	}

	return p.store.setZone(ctx, req.Message.Community, zone, req.Message.Time)
}

// sendDue sends the posts whose time has come. Each is moved to its next time
// before it is sent, so a crash loses a post and never repeats it. A failed one
// is moved back and tried again on the next call, until it is too late.
func (p *posts) sendDue(ctx context.Context, transport messaging.Transport, now time.Time) error {
	due, err := p.store.due(ctx, now)
	if err != nil {
		return err
	}

	failures := make([]error, 0, len(due))
	for i := range due {
		failures = append(failures, p.send(ctx, transport, due[i], now))
	}

	return errors.Join(failures...)
}

func (p *posts) send(ctx context.Context, transport messaging.Transport, planned post, now time.Time) error {
	zone, err := p.store.zone(ctx, planned.community)
	if err != nil {
		return err
	}

	claimed := planned
	claimed.next = planned.plan.next(now, zone)

	moved, err := p.store.move(ctx, planned, claimed.next)
	if err != nil || !moved {
		return err
	}

	if now.Sub(planned.next) > lateness {
		p.log.WarnContext(ctx, "scheduled post skipped, too late", "post", planned.id, "community", planned.community,
			"due", planned.next)

		return nil
	}

	err = messaging.Publish(ctx, transport, planned.channel, planned.text)
	if err == nil {
		return nil
	}

	// A bot that is stopping still puts the post back.
	_, restoreErr := p.store.move(context.WithoutCancel(ctx), claimed, planned.next)

	return errors.Join(fmt.Errorf("send post %d to %s: %w", planned.id, planned.channel, err), restoreErr)
}
