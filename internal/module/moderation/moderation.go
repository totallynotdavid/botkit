// Package moderation is the module that warns, times out and removes members,
// and reports each action in a channel.
package moderation

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/module"
)

const (
	day = 24 * time.Hour
	// maxTimeout is Discord's limit.
	maxTimeout = 28 * day

	dateLayout = "2006-01-02"

	off = "off"
	// logKey is the channel that gets the reports.
	logKey = "log_channel"
)

type moderation struct {
	store    *store
	settings *module.Settings
	log      *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	settings, err := module.OpenSettings(ctx, host, "moderation")
	if err != nil {
		return module.Module{}, fmt.Errorf("set up moderation: %w", err)
	}

	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &moderation{store: store, settings: settings, log: host.Log}

	return module.Module{Commands: feature.commands(), OnMove: follow}, nil
}

func (m *moderation) commands() []module.Command {
	member := bot.Param{Name: "member", Description: "Who", Kind: bot.Member, Required: true}
	reason := bot.Param{Name: "reason", Description: "Why, for the record and the member"}

	anyone, because := member, reason
	anyone.Required, because.Required = false, true

	return []module.Command{
		{
			Name:        "warnings",
			Description: "Show your warnings, or a member's",
			Usage:       "warnings [@member]",
			Examples:    []string{"warnings", "warnings @luis"},
			Params:      []bot.Param{anyone},
			Run:         m.warnings,
		},
		{
			Name:        "warn",
			Description: "Warn a member and keep a record",
			Usage:       "warn <@member> <reason>",
			Examples:    []string{"warn @luis Please keep it civil"},
			Params:      []bot.Param{member, because},
			Run:         m.warn,
		},
		{
			Name:        "unwarn",
			Description: "Remove a member's latest warning",
			Usage:       "unwarn <@member>",
			Examples:    []string{"unwarn @luis"},
			Params:      []bot.Param{member},
			Run:         m.unwarn,
		},
		{
			Name:        "timeout",
			Description: "Stop a member from writing for a while",
			Usage:       "timeout <@member> <10m | 2h | 7d | off> [reason]",
			Examples:    []string{"timeout @luis 10m Spam", "timeout @luis off"},
			Params: []bot.Param{
				member, {Name: "duration", Description: "Such as 10m, 2h or 7d, or off to end it", Required: true}, reason,
			},
			Does: []bot.Action{bot.TimeOutMember},
			Run:  m.timeOut,
		},
		{
			Name:        "kick",
			Description: "Remove a member from the community",
			Usage:       "kick <@member> [reason]",
			Examples:    []string{"kick @luis Spam"},
			Params:      []bot.Param{member, reason},
			Does:        []bot.Action{bot.KickMember},
			Run:         m.kick,
		},
		{
			Name:        "modlog",
			Description: "Report every moderation action in a channel",
			Usage:       "modlog <#channel | here | announcements> | off",
			Examples:    []string{"modlog #mod-log", "modlog off"},
			Params:      []bot.Param{{Name: "channel", Description: "A channel, here, or off", Required: true}},
			Run:         m.configureLog,
		},
	}
}

func (m *moderation) warn(ctx context.Context, req module.Request) error {
	member, reason, err := target(ctx, req, bot.WarnMember)
	if err != nil {
		return err
	}

	if reason == "" {
		return req.Incomplete()
	}

	err = module.CheckLength(reason)
	if err != nil {
		return err
	}

	err = m.store.warn(ctx, req.Message.Community, member.Address,
		warning{moderator: req.Message.User, reason: reason, at: req.Message.Time})
	if err != nil {
		return err
	}

	given, err := m.store.warnings(ctx, req.Message.Community, member.Address)
	if err != nil {
		return err
	}

	err = req.Reply(ctx, "%s, this is warning %d: %s", member.Mention, len(given), reason)
	if err != nil {
		return err
	}

	return m.record(ctx, req, "warned "+member.Name, reason)
}

func (m *moderation) unwarn(ctx context.Context, req module.Request) error {
	member, _, err := target(ctx, req, bot.WarnMember)
	if err != nil {
		return err
	}

	removed, err := m.store.unwarn(ctx, req.Message.Community, member.Address)
	if err != nil {
		return err
	}

	if !removed {
		return bot.Refuse("%s has no warnings.", member.Name)
	}

	return m.record(ctx, req, "removed the latest warning of "+member.Name, "")
}

func (m *moderation) warnings(ctx context.Context, req module.Request) error {
	ref, _ := module.CutWord(req.Args)
	if ref == "" {
		ref = string(req.Message.User)
	}

	member, err := req.Member(ctx, ref)
	if err != nil {
		return err
	}

	if member.Address != req.Message.User {
		err = req.Authorize(ctx, bot.WarnMember, member.Address)
		if err != nil {
			return err
		}
	}

	given, err := m.store.warnings(ctx, req.Message.Community, member.Address)
	if err != nil {
		return err
	}

	if len(given) == 0 {
		return req.Reply(ctx, "%s has no warnings.", member.Name)
	}

	var list strings.Builder

	for i, entry := range given {
		fmt.Fprintf(&list, "\n%d. %s: %s", i+1, entry.at.UTC().Format(dateLayout), entry.reason)
	}

	return req.Reply(ctx, "Warnings of %s:%s", member.Name, list.String())
}

func (m *moderation) timeOut(ctx context.Context, req module.Request) error {
	server, err := req.TimeOuts()
	if err != nil {
		return err
	}

	member, rest, err := target(ctx, req, bot.TimeOutMember)
	if err != nil {
		return err
	}

	span, reason := module.CutWord(rest)
	if span == "" {
		return req.Incomplete()
	}

	var until time.Time

	done := "lifted the timeout of " + member.Name

	if span != off {
		length, valid := parseSpan(span)
		if !valid {
			return bot.Refuse("I can't read %q as a length of time up to 28 days. Use 10m, 2h, 7d or off.", span)
		}

		until = req.Message.Time.Add(length)
		done = "timed out " + member.Name + " for " + span
	}

	err = server.TimeOut(ctx, req.Message.Community, member.Address, until, reason)
	if err != nil {
		return fmt.Errorf("time out: %w", err)
	}

	return m.record(ctx, req, done, reason)
}

func (m *moderation) kick(ctx context.Context, req module.Request) error {
	member, reason, err := target(ctx, req, bot.KickMember)
	if err != nil {
		return err
	}

	err = req.Server.Kick(ctx, req.Message.Community, member.Address, reason)
	if err != nil {
		return fmt.Errorf("kick: %w", err)
	}

	return m.record(ctx, req, "kicked "+member.Name, reason)
}

func (m *moderation) configureLog(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, bot.ManageCommunity, "")
	if err != nil {
		return err
	}

	switch req.Args {
	case "":
		return req.Incomplete()
	case off:
		return m.settings.Set(ctx, req.Message.Community, logKey, "")
	default:
		return m.settings.SetChannel(ctx, req, logKey, req.Args)
	}
}

// record reports a finished action in the moderation log, if there is one. The
// action stands when the report fails, so the moderator hears about the log and
// the command still succeeds.
func (m *moderation) record(ctx context.Context, req module.Request, done, reason string) error {
	channel, err := m.settings.Get(ctx, req.Message.Community, logKey)
	if err != nil || channel == "" {
		return err
	}

	entry := moderatorName(req.Message) + " " + done
	if reason != "" {
		entry += ": " + reason
	}

	err = req.Chat.SendTo(ctx, bot.Address(channel), entry)
	if err != nil {
		m.log.WarnContext(ctx, "moderation log not written",
			"community", req.Message.Community, "channel", channel, "error", err)

		return req.Reply(ctx, "Done, but I can't write in the moderation log. Check my permissions there.")
	}

	return nil
}

// target reads the member a moderation command starts with and checks that the
// author may do action to them.
func target(ctx context.Context, req module.Request, action bot.Action) (member bot.Entity, rest string, err error) {
	ref, rest := module.CutWord(req.Args)
	if ref == "" {
		return bot.Entity{}, "", req.Incomplete()
	}

	member, err = req.Member(ctx, ref)
	if err != nil {
		return bot.Entity{}, "", err
	}

	err = req.Authorize(ctx, action, member.Address)
	if err != nil {
		return bot.Entity{}, "", err
	}

	return member, rest, nil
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
