// Package moderation is the module that warns, times out and removes members,
// enforces moderation guardrails, and reports each action in a channel and
// SQLite audit log.
package moderation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	day = 24 * time.Hour
	// maxTimeout is Discord's limit.
	maxTimeout = 28 * day

	defaultWarnWindow   = day
	defaultDailyKickCap = 2

	dateLayout = "2006-01-02"

	off           = "off"
	logKey        = "log_channel"
	warnWindowKey = "warn_window"
	dailyCapKey   = "daily_kick_cap"

	actionWarn      = "warn"
	actionUnwarn    = "unwarn"
	actionTimeout   = "timeout"
	actionUntimeout = "untimeout"
	actionKick      = "kick"

	outcomeOK      = "ok"
	outcomeRefused = "refused"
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

	return module.Module{Name: "moderation", About: "Warns members, times them out and removes them.", Commands: feature.commands(), Tools: feature.tools(), OnMove: follow}, nil
}

func (m *moderation) commands() []module.Command {
	member := messaging.Param{Name: "member", Description: "Who", Kind: messaging.Member, Required: true}
	reason := messaging.Param{Name: "reason", Description: "Why, for the record and the member"}

	anyone, because := member, reason
	anyone.Required, because.Required = false, true

	return append(m.memberCommands(member, anyone, reason, because), m.configCommands()...)
}

func (m *moderation) memberCommands(member, anyone, reason, because messaging.Param) []module.Command {
	return []module.Command{
		{
			Name:        "warnings",
			Description: "Show your warnings, or a member's",
			Usage:       "warnings [@member]",
			Examples:    []string{"warnings", "warnings @luis"},
			Params:      []messaging.Param{anyone},
			Run:         m.warnings,
		},
		{
			Name:        actionWarn,
			Description: "Warn a member and keep a record",
			Usage:       "warn <@member> <reason>",
			Examples:    []string{"warn @luis Please keep it civil"},
			Params:      []messaging.Param{member, because},
			Run:         m.warn,
		},
		{
			Name:        actionUnwarn,
			Description: "Remove a member's latest warning",
			Usage:       "unwarn <@member>",
			Examples:    []string{"unwarn @luis"},
			Params:      []messaging.Param{member},
			Run:         m.unwarn,
		},
		{
			Name:        actionTimeout,
			Description: "Stop a member from writing for a while",
			Usage:       "timeout <@member> <10m | 2h | 7d | off> [reason]",
			Examples:    []string{"timeout @luis 10m Spam", "timeout @luis off"},
			Params: []messaging.Param{
				member, {Name: "duration", Description: "Such as 10m, 2h or 7d, or off to end it", Required: true}, reason,
			},
			Does: []messaging.Action{messaging.TimeOutMember},
			Run:  m.timeOut,
		},
		{
			Name:        actionKick,
			Description: "Remove a member from the community",
			Usage:       "kick <@member> [reason]",
			Examples:    []string{"kick @luis Spam"},
			Params:      []messaging.Param{member, reason},
			Does:        []messaging.Action{messaging.KickMember},
			Run:         m.kick,
		},
	}
}

func (m *moderation) configCommands() []module.Command {
	return []module.Command{
		{
			Name:        "modlog",
			Description: "Report every moderation action in a channel",
			Usage:       "modlog <#channel | here | announcements> | off",
			Examples:    []string{"modlog #mod-log", "modlog off"},
			Params:      []messaging.Param{{Name: "channel", Description: "A channel, here, or off", Required: true}},
			Run:         m.configureLog,
		},
		{
			Name:        "modguard",
			Description: "Show or set kick guardrails (warn window and daily cap)",
			Usage:       "modguard [warn <duration | off> | cap <number | off>]",
			Examples:    []string{"modguard", "modguard warn 12h", "modguard cap 5"},
			Params: []messaging.Param{
				{Name: "rule", Description: "warn or cap", Choices: []string{actionWarn, "cap"}},
				{Name: "value", Description: "Duration, positive count, or off"},
			},
			Run: m.modguard,
		},
	}
}

func (m *moderation) warn(ctx context.Context, req module.Request) error {
	member, reason, err := m.target(ctx, req, actionWarn, messaging.WarnMember)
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

	err = m.audit(ctx, req, actionWarn, outcomeOK, member.Address, reason)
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
	member, _, err := m.target(ctx, req, actionUnwarn, messaging.WarnMember)
	if err != nil {
		return err
	}

	removed, err := m.store.unwarn(ctx, req.Message.Community, member.Address)
	if err != nil {
		return err
	}

	if !removed {
		return messaging.Refuse("%s has no warnings.", member.Name)
	}

	err = m.audit(ctx, req, actionUnwarn, outcomeOK, member.Address, "")
	if err != nil {
		return err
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
		err = req.Authorize(ctx, messaging.WarnMember, member.Address)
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

	member, rest, err := m.target(ctx, req, actionTimeout, messaging.TimeOutMember)
	if err != nil {
		return err
	}

	span, reason := module.CutWord(rest)
	if span == "" {
		return req.Incomplete()
	}

	until, done, auditAction, err := parseTimeoutArgs(req.Message.Time, span, member.Name)
	if err != nil {
		return err
	}

	err = server.TimeOut(ctx, req.Message.Community, member.Address, until, reason)
	if err != nil {
		return fmt.Errorf("time out: %w", err)
	}

	err = m.audit(ctx, req, auditAction, outcomeOK, member.Address, reason)
	if err != nil {
		return err
	}

	return m.record(ctx, req, done, reason)
}

func parseTimeoutArgs(now time.Time, span, name string) (until time.Time, done, action string, err error) {
	if span == off {
		return time.Time{}, "lifted the timeout of " + name, actionUntimeout, nil
	}

	length, valid := parseSpan(span)
	if !valid {
		return time.Time{}, "", "",
			messaging.Refuse("I can't read %q as a length of time up to 28 days. Use 10m, 2h, 7d or off.", span)
	}

	return now.Add(length), "timed out " + name + " for " + span, actionTimeout, nil
}

func (m *moderation) kick(ctx context.Context, req module.Request) error {
	member, reason, err := m.target(ctx, req, actionKick, messaging.KickMember)
	if err != nil {
		return err
	}

	return m.remove(ctx, req, member, reason)
}

// remove kicks a member whom the author may kick, unless a guardrail forbids it.
func (m *moderation) remove(ctx context.Context, req module.Request, member messaging.Entity, reason string) error {
	err := m.checkKickGuardrails(ctx, req, member)
	if err != nil {
		return err
	}

	err = req.Server.Kick(ctx, req.Message.Community, member.Address, reason)
	if err != nil {
		if _, refused := errors.AsType[*messaging.RefusalError](err); refused {
			err = errors.Join(err, m.audit(ctx, req, actionKick, outcomeRefused, member.Address, err.Error()))
		}

		return fmt.Errorf("kick: %w", err)
	}

	err = m.audit(ctx, req, actionKick, outcomeOK, member.Address, reason)
	if err != nil {
		return err
	}

	return m.record(ctx, req, "kicked "+member.Name, reason)
}

func (m *moderation) checkKickGuardrails(ctx context.Context, req module.Request, member messaging.Entity) error {
	err := m.checkWarnWindow(ctx, req, member)
	if err != nil {
		return err
	}

	return m.checkDailyKickCap(ctx, req, member)
}

func (m *moderation) checkWarnWindow(ctx context.Context, req module.Request, member messaging.Entity) error {
	window, required, err := m.warnWindow(ctx, req.Message.Community)
	if err != nil || !required {
		return err
	}

	warned, err := m.store.hasWarningSince(ctx, req.Message.Community, member.Address, req.Message.Time.Add(-window))
	if err != nil || warned {
		return err
	}

	err = m.audit(ctx, req, actionKick, outcomeRefused, member.Address, "no recent warning")
	if err != nil {
		return err
	}

	return messaging.Refuse("Warn %s before kicking them (no warning in the last %s).",
		member.Name, formatDuration(window))
}

func (m *moderation) checkDailyKickCap(ctx context.Context, req module.Request, member messaging.Entity) error {
	limit, enabled, err := m.dailyKickCap(ctx, req.Message.Community)
	if err != nil || !enabled {
		return err
	}

	used, err := m.store.kicksSince(ctx, req.Message.Community, req.Message.Time.Add(-day))
	if err != nil || used < limit {
		return err
	}

	err = m.audit(ctx, req, actionKick, outcomeRefused, member.Address, "daily kick cap reached")
	if err != nil {
		return err
	}

	return messaging.Refuse("Daily kick limit reached (%d in the last 24h). Try again later or adjust with `%smodguard cap`.",
		limit, req.Prefix)
}

func (m *moderation) warnWindow(ctx context.Context, community messaging.Address) (window time.Duration, enabled bool, err error) {
	raw, err := m.settings.Get(ctx, community, warnWindowKey)
	if err != nil {
		return 0, false, err
	}

	if raw == "" {
		return defaultWarnWindow, true, nil
	}

	if raw == off {
		return 0, false, nil
	}

	span, valid := parseSpan(raw)
	if !valid {
		return defaultWarnWindow, true, nil
	}

	return span, true, nil
}

func (m *moderation) dailyKickCap(ctx context.Context, community messaging.Address) (limit int, enabled bool, err error) {
	raw, err := m.settings.Get(ctx, community, dailyCapKey)
	if err != nil {
		return 0, false, err
	}

	if raw == "" {
		return defaultDailyKickCap, true, nil
	}

	if raw == off {
		return 0, false, nil
	}

	return parsePositiveIntOrDefault(raw, defaultDailyKickCap), true, nil
}

func parsePositiveIntOrDefault(raw string, fallback int) int {
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 {
		return fallback
	}

	return limit
}

func (m *moderation) configureLog(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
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

func (m *moderation) modguard(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	rule, val := module.CutWord(req.Args)
	if rule == "" {
		return m.showGuardrails(ctx, req)
	}

	switch strings.ToLower(rule) {
	case actionWarn:
		return m.setWarnWindow(ctx, req, val)
	case "cap":
		return m.setDailyCap(ctx, req, val)
	default:
		return req.Incomplete()
	}
}

func (m *moderation) showGuardrails(ctx context.Context, req module.Request) error {
	window, warnRequired, err := m.warnWindow(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	capLimit, capEnabled, err := m.dailyKickCap(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	used, err := m.store.kicksSince(ctx, req.Message.Community, req.Message.Time.Add(-day))
	if err != nil {
		return err
	}

	warnText := off
	if warnRequired {
		warnText = formatDuration(window)
	}

	capText := off
	if capEnabled {
		capText = fmt.Sprintf("%d per 24h (%d used)", capLimit, used)
	}

	return req.Reply(ctx, "Moderation guardrails:\n• Warn before kick: %s\n• Daily kick cap: %s\n• Self/bot protection: always on",
		warnText, capText)
}

func (m *moderation) setWarnWindow(ctx context.Context, req module.Request, val string) error {
	val, extra := module.CutWord(val)
	if val == "" || extra != "" {
		return req.Incomplete()
	}

	if strings.EqualFold(val, off) {
		err := m.settings.Set(ctx, req.Message.Community, warnWindowKey, off)
		if err != nil {
			return err
		}

		return req.Reply(ctx, "Warn-before-kick requirement disabled.")
	}

	span, valid := parseSpan(val)
	if !valid {
		return messaging.Refuse("I can't read %q as a warn window up to 28 days. Use 12h, 24h, 7d or off.", val)
	}

	err := m.settings.Set(ctx, req.Message.Community, warnWindowKey, span.String())
	if err != nil {
		return err
	}

	return req.Reply(ctx, "Warn-before-kick window set to %s.", formatDuration(span))
}

func (m *moderation) setDailyCap(ctx context.Context, req module.Request, val string) error {
	val, extra := module.CutWord(val)
	if val == "" || extra != "" {
		return req.Incomplete()
	}

	if strings.EqualFold(val, off) {
		err := m.settings.Set(ctx, req.Message.Community, dailyCapKey, off)
		if err != nil {
			return err
		}

		return req.Reply(ctx, "Daily kick cap disabled.")
	}

	limit, convErr := strconv.Atoi(val)
	if convErr != nil || limit < 1 {
		return messaging.Refuse("Daily kick cap must be a positive number or `off`.")
	}

	err := m.settings.Set(ctx, req.Message.Community, dailyCapKey, strconv.Itoa(limit))
	if err != nil {
		return err
	}

	return req.Reply(ctx, "Daily kick cap set to %d per 24h.", limit)
}

// record reports a finished action in the moderation log channel, if there is
// one. The action stands when the report fails, so the moderator hears about
// the log and the command still succeeds.
func (m *moderation) record(ctx context.Context, req module.Request, done, reason string) error {
	channel, err := m.settings.Get(ctx, req.Message.Community, logKey)
	if err != nil || channel == "" {
		return err
	}

	entry := moderatorName(req.Message) + " " + done
	if reason != "" {
		entry += ": " + reason
	}

	err = req.Chat.SendTo(ctx, messaging.Address(channel), entry)
	if err != nil {
		m.log.WarnContext(ctx, "moderation log not written",
			"community", req.Message.Community, "channel", channel, "error", err)

		return req.Reply(ctx, "Done, but I can't write in the moderation log. Check my permissions there.")
	}

	return nil
}

func (m *moderation) audit(
	ctx context.Context, req module.Request, action, outcome string, member messaging.Address, reason string,
) error {
	return m.store.audit(ctx, auditEntry{
		community: req.Message.Community,
		action:    action,
		outcome:   outcome,
		member:    member,
		moderator: req.Message.User,
		reason:    reason,
		at:        req.Message.Time,
	})
}

// target reads the member a moderation command starts with, checks that the
// author may do action to them, and enforces self/bot protection invariants.
func (m *moderation) target(
	ctx context.Context, req module.Request, opName string, action messaging.Action,
) (member messaging.Entity, rest string, err error) {
	ref, rest := module.CutWord(req.Args)
	if ref == "" {
		return messaging.Entity{}, "", req.Incomplete()
	}

	member, err = m.find(ctx, req, ref, opName, action)

	return member, rest, err
}

// find is target for a member named by ref.
func (m *moderation) find(
	ctx context.Context, req module.Request, ref, opName string, action messaging.Action,
) (messaging.Entity, error) {
	member, err := req.Member(ctx, ref)
	if err != nil {
		return messaging.Entity{}, err
	}

	err = req.Authorize(ctx, action, member.Address)
	if err != nil {
		if _, refused := errors.AsType[*messaging.RefusalError](err); refused {
			err = errors.Join(err, m.audit(ctx, req, opName, outcomeRefused, member.Address, err.Error()))
		}

		return messaging.Entity{}, err
	}

	if member.Address == req.Message.User {
		auditErr := m.audit(ctx, req, opName, outcomeRefused, member.Address, "self target")
		if auditErr != nil {
			return messaging.Entity{}, auditErr
		}

		return messaging.Entity{}, messaging.Deny("You can't moderate yourself.")
	}

	if isSelfTarget(req.Server, member.Address) {
		auditErr := m.audit(ctx, req, opName, outcomeRefused, member.Address, "bot target")
		if auditErr != nil {
			return messaging.Entity{}, auditErr
		}

		return messaging.Entity{}, messaging.Deny("I can't moderate myself.")
	}

	return member, nil
}

func isSelfTarget(server messaging.Community, member messaging.Address) bool {
	self, ok := server.(messaging.Self)
	if !ok {
		return false
	}

	own := self.SelfAddress()

	return own != "" && member == own
}

func moderatorName(msg messaging.Message) string {
	if msg.PushName == "" {
		return string(msg.User)
	}

	return msg.PushName
}

func formatDuration(span time.Duration) string {
	if span%day == 0 {
		return fmt.Sprintf("%dd", int(span/day))
	}

	if span%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(span/time.Hour))
	}

	return span.String()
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
