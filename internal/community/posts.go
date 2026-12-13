package community

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
)

const (
	maxPosts = 25
	// lateness is how long after its time a post is still worth sending, when the
	// bot was down or the service refused it.
	lateness = 15 * time.Minute

	previewLength = 60
	nextLayout    = "Mon 2006-01-02 15:04"
)

func (a *App) postCommand() *serverCommand {
	const name = "post"

	return a.command(name, "Post a message every day or every week",
		"post daily <hh:mm> <#channel> <text> | weekly <day> <hh:mm> <#channel> <text>",
		[]string{"post daily 09:00 #general Good morning!", "post weekly fri 18:00 #general Game night in an hour"},
		func(ctx context.Context, req request) error {
			err := req.authorize(ctx, bot.ManageCommunity, "")
			if err != nil {
				return err
			}

			if req.args == "" {
				return a.usage(name)
			}

			plan, rest, err := parseSchedule(req.args)
			if err != nil {
				return err
			}

			ref, text := cutWord(rest)
			if text == "" {
				return a.usage(name)
			}

			err = checkLength(text)
			if err != nil {
				return err
			}

			channel, err := req.channel(ctx, ref)
			if err != nil {
				return err
			}

			return a.schedule(ctx, req, post{
				community: req.msg.Community, channel: channel.Address, plan: plan, text: text, author: req.msg.User,
			}, channel.Mention)
		})
}

func (a *App) schedule(ctx context.Context, req request, planned post, channel string) error {
	existing, err := a.store.posts(ctx, planned.community)
	if err != nil {
		return err
	}

	if len(existing) >= maxPosts {
		return bot.Refuse("There are already %d scheduled posts. Remove one with `%sunpost` first.", maxPosts, a.prefix)
	}

	zone, err := a.store.zone(ctx, planned.community)
	if err != nil {
		return err
	}

	planned.next = planned.plan.next(req.msg.Time, zone)

	number, err := a.store.addPost(ctx, planned)
	if err != nil {
		return err
	}

	return req.reply(ctx, "Post %d goes to %s. Next: %s (%s).",
		number, channel, planned.next.In(zone).Format(nextLayout), zone)
}

func (a *App) postsCommand() *serverCommand {
	return a.command("posts", "List the scheduled posts", "posts", []string{"posts"},
		func(ctx context.Context, req request) error {
			err := req.authorize(ctx, bot.ManageCommunity, "")
			if err != nil {
				return err
			}

			planned, err := a.store.posts(ctx, req.msg.Community)
			if err != nil {
				return err
			}

			zone, err := a.store.zone(ctx, req.msg.Community)
			if err != nil {
				return err
			}

			if len(planned) == 0 {
				return req.reply(ctx, "There are no scheduled posts.")
			}

			var list strings.Builder

			for i := range planned {
				entry := &planned[i]
				fmt.Fprintf(&list, "\n%d. %s, next %s: %s",
					entry.id, entry.plan, entry.next.In(zone).Format(nextLayout), preview(entry.text))
			}

			return req.reply(ctx, "Scheduled posts (%s):%s", zone, list.String())
		})
}

func (a *App) unpostCommand() *serverCommand {
	const name = "unpost"

	return a.command(name, "Remove a scheduled post", "unpost <number>", []string{"unpost 3"},
		func(ctx context.Context, req request) error {
			err := req.authorize(ctx, bot.ManageCommunity, "")
			if err != nil {
				return err
			}

			number, err := strconv.ParseInt(req.args, 10, 64)
			if err != nil {
				return a.usage(name)
			}

			removed, err := a.store.removePost(ctx, req.msg.Community, number)
			if err != nil {
				return err
			}

			if !removed {
				return bot.Refuse("There is no post %d. See `%sposts`.", number, a.prefix)
			}

			return nil
		})
}

func (a *App) timezoneCommand() *serverCommand {
	return a.command("timezone", "Show or set the clock the posts follow", "timezone [Area/City]",
		[]string{"timezone", "timezone America/Lima"},
		func(ctx context.Context, req request) error {
			if req.args == "" {
				zone, err := a.store.zone(ctx, req.msg.Community)
				if err != nil {
					return err
				}

				return req.reply(ctx, "Posts follow the clock of %s, where it is %s.",
					zone, req.msg.Time.In(zone).Format(clockLayout))
			}

			err := req.authorize(ctx, bot.ManageCommunity, "")
			if err != nil {
				return err
			}

			zone, err := time.LoadLocation(req.args)
			if err != nil || zone == time.Local { //nolint:gosmopolitan // it refuses "Local", the clock of the bot's host.
				return bot.Refuse("I don't know the timezone %q. Use a name like America/Lima or Europe/Madrid.", req.args)
			}

			return a.store.setZone(ctx, req.msg.Community, zone, req.msg.Time)
		})
}

// SendDue sends the posts whose time has come. Each is moved to its next time
// before it is sent, so a crash loses a post and never repeats it. A failed one
// is moved back and tried again on the next call, until it is too late.
func (a *App) SendDue(ctx context.Context, transport bot.Transport, now time.Time) error {
	due, err := a.store.duePosts(ctx, now)
	if err != nil {
		return err
	}

	var failures []error

	for i := range due {
		failures = append(failures, a.sendPost(ctx, transport, due[i], now))
	}

	return errors.Join(failures...)
}

func (a *App) sendPost(ctx context.Context, transport bot.Transport, planned post, now time.Time) error {
	zone, err := a.store.zone(ctx, planned.community)
	if err != nil {
		return err
	}

	claimed := planned
	claimed.next = planned.plan.next(now, zone)

	moved, err := a.store.movePost(ctx, planned, claimed.next)
	if err != nil || !moved {
		return err
	}

	if now.Sub(planned.next) > lateness {
		a.log.WarnContext(ctx, "scheduled post skipped, too late", "post", planned.id, "community", planned.community,
			"due", planned.next)

		return nil
	}

	err = transport.SendText(ctx, planned.channel, planned.text)
	if err == nil {
		return nil
	}

	// A bot that is stopping still puts the post back.
	_, restoreErr := a.store.movePost(context.WithoutCancel(ctx), claimed, planned.next)

	return errors.Join(fmt.Errorf("send post %d to %s: %w", planned.id, planned.channel, err), restoreErr)
}

// preview is the start of text, on one line.
func preview(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= previewLength {
		return string(runes)
	}

	return string(runes[:previewLength]) + "…"
}
