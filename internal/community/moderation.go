package community

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
)

const (
	day = 24 * time.Hour
	// maxTimeout is Discord's limit.
	maxTimeout = 28 * day

	dateLayout = "2006-01-02"
)

func (a *App) warnCommand() *serverCommand {
	const name = "warn"

	return a.command(name, "Warn a member and keep a record", "warn <@member> <reason>",
		[]string{"warn @luis Please keep it civil"},
		func(ctx context.Context, req request) error {
			member, reason, err := a.target(ctx, req, name, bot.WarnMember)
			if err != nil {
				return err
			}

			if reason == "" {
				return a.usage(name)
			}

			err = checkLength(reason)
			if err != nil {
				return err
			}

			err = a.store.warn(ctx, req.msg.Community, member.Address,
				warning{moderator: req.msg.User, reason: reason, at: req.msg.Time})
			if err != nil {
				return err
			}

			given, err := a.store.warnings(ctx, req.msg.Community, member.Address)
			if err != nil {
				return err
			}

			err = req.reply(ctx, "%s, this is warning %d: %s", member.Mention, len(given), reason)
			if err != nil {
				return err
			}

			return a.record(ctx, req, "warned "+member.Name, reason)
		})
}

func (a *App) unwarnCommand() *serverCommand {
	const name = "unwarn"

	return a.command(name, "Remove a member's latest warning", "unwarn <@member>", []string{"unwarn @luis"},
		func(ctx context.Context, req request) error {
			member, _, err := a.target(ctx, req, name, bot.WarnMember)
			if err != nil {
				return err
			}

			removed, err := a.store.unwarn(ctx, req.msg.Community, member.Address)
			if err != nil {
				return err
			}

			if !removed {
				return bot.Refuse("%s has no warnings.", member.Name)
			}

			return a.record(ctx, req, "removed the latest warning of "+member.Name, "")
		})
}

func (a *App) warningsCommand() *serverCommand {
	return a.command("warnings", "Show your warnings, or a member's", "warnings [@member]",
		[]string{"warnings", "warnings @luis"},
		func(ctx context.Context, req request) error {
			ref, _ := cutWord(req.args)
			if ref == "" {
				ref = string(req.msg.User)
			}

			member, err := req.member(ctx, ref)
			if err != nil {
				return err
			}

			if member.Address != req.msg.User {
				err = req.authorize(ctx, bot.WarnMember, member.Address)
				if err != nil {
					return err
				}
			}

			given, err := a.store.warnings(ctx, req.msg.Community, member.Address)
			if err != nil {
				return err
			}

			if len(given) == 0 {
				return req.reply(ctx, "%s has no warnings.", member.Name)
			}

			var list strings.Builder

			for i, entry := range given {
				fmt.Fprintf(&list, "\n%d. %s: %s", i+1, entry.at.UTC().Format(dateLayout), entry.reason)
			}

			return req.reply(ctx, "Warnings of %s:%s", member.Name, list.String())
		})
}

func (a *App) timeoutCommand() *serverCommand {
	const name = "timeout"

	return a.command(name, "Stop a member from writing for a while", "timeout <@member> <10m | 2h | 7d | off> [reason]",
		[]string{"timeout @luis 10m Spam", "timeout @luis off"},
		func(ctx context.Context, req request) error {
			member, rest, err := a.target(ctx, req, name, bot.TimeOutMember)
			if err != nil {
				return err
			}

			span, reason := cutWord(rest)
			if span == "" {
				return a.usage(name)
			}

			var until time.Time

			done := "lifted the timeout of " + member.Name

			if span != off {
				length, valid := parseSpan(span)
				if !valid {
					return bot.Refuse("I can't read %q as a length of time up to 28 days. Use 10m, 2h, 7d or off.", span)
				}

				until = req.msg.Time.Add(length)
				done = "timed out " + member.Name + " for " + span
			}

			err = req.server.TimeOut(ctx, req.msg.Community, member.Address, until, reason)
			if err != nil {
				return fmt.Errorf("time out: %w", err)
			}

			return a.record(ctx, req, done, reason)
		})
}

func (a *App) kickCommand() *serverCommand {
	const name = "kick"

	return a.command(name, "Remove a member from the server", "kick <@member> [reason]", []string{"kick @luis Spam"},
		func(ctx context.Context, req request) error {
			member, reason, err := a.target(ctx, req, name, bot.KickMember)
			if err != nil {
				return err
			}

			err = req.server.Kick(ctx, req.msg.Community, member.Address, reason)
			if err != nil {
				return fmt.Errorf("kick: %w", err)
			}

			return a.record(ctx, req, "kicked "+member.Name, reason)
		})
}

func (a *App) modlogCommand() *serverCommand {
	const name = "modlog"

	return a.command(name, "Report every moderation action in a channel", "modlog <#channel> | off",
		[]string{"modlog #mod-log", "modlog off"},
		func(ctx context.Context, req request) error {
			err := req.authorize(ctx, bot.ManageCommunity, "")
			if err != nil {
				return err
			}

			switch req.args {
			case "":
				return a.usage(name)
			case off:
				return a.store.set(ctx, req.msg.Community, logChannel, "")
			default:
				return a.setChannel(ctx, req, logChannel, req.args)
			}
		})
}

// target reads the member a moderation command starts with and checks that the
// author may do action to them.
func (a *App) target(ctx context.Context, req request, name string, action bot.Action) (member bot.Entity, rest string, err error) {
	ref, rest := cutWord(req.args)
	if ref == "" {
		return bot.Entity{}, "", a.usage(name)
	}

	member, err = req.member(ctx, ref)
	if err != nil {
		return bot.Entity{}, "", err
	}

	err = req.authorize(ctx, action, member.Address)
	if err != nil {
		return bot.Entity{}, "", err
	}

	return member, rest, nil
}

// record reports a finished action in the moderation log, if there is one. The
// action stands when the report fails, so the moderator hears about the log and
// the command still succeeds.
func (a *App) record(ctx context.Context, req request, done, reason string) error {
	channel, err := a.store.setting(ctx, req.msg.Community, logChannel)
	if err != nil || channel == "" {
		return err
	}

	entry := moderatorName(req.msg) + " " + done
	if reason != "" {
		entry += ": " + reason
	}

	err = req.chat.SendTo(ctx, bot.Address(channel), entry)
	if err != nil {
		a.log.WarnContext(ctx, "moderation log not written", "community", req.msg.Community, "channel", channel, "error", err)

		return req.reply(ctx, "Done, but I can't write in the moderation log. Check my permissions there.")
	}

	return nil
}

func moderatorName(msg bot.Message) string {
	if msg.PushName == "" {
		return string(msg.User)
	}

	return msg.PushName
}

// parseSpan reads a length of time, adding days to the units Go knows.
func parseSpan(text string) (time.Duration, bool) {
	days, isDays := strings.CutSuffix(text, "d")
	if isDays {
		count, err := strconv.Atoi(days)
		// Comparing the count first keeps the product from overflowing.
		if err != nil || count <= 0 || count > int(maxTimeout/day) {
			return 0, false
		}

		return time.Duration(count) * day, true
	}

	span, err := time.ParseDuration(text)

	return span, err == nil && span > 0 && span <= maxTimeout
}
