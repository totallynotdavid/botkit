// Package spam is the module that removes spam from group chats. It deletes
// what matches its rules and bans whoever keeps sending it.
package spam

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	name = "spam"
	// strikes removals within strikeWindow cost the author their place.
	strikes      = 3
	strikeWindow = 24 * time.Hour
)

type filter struct {
	store store
	rate  *rate
	log   *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	opened, err := openStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &filter{store: opened, rate: newRate(), log: host.Log}

	return module.Module{
		Name:     name,
		About:    "Removes floods, repeats, blocked words and links from newcomers.",
		Commands: feature.commands(),
		Screen:   feature.screen,
		OnJoin:   feature.welcome,
		OnMove:   opened.move,
		OnDelete: opened.forget,
		Page:     feature.page(),
	}, nil
}

func (f *filter) welcome(ctx context.Context, join messaging.MemberJoined, _ *messaging.Chat) error {
	return f.store.join(ctx, join.Community, join.User)
}

func (f *filter) screen(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (bool, error) {
	if !msg.Group || msg.FromMe {
		return true, nil
	}

	reason, err := f.judge(ctx, msg)
	if err != nil {
		return true, err
	}

	if reason == "" {
		return true, f.kept(ctx, msg)
	}

	community, err := chat.Community()
	if err != nil {
		return true, fmt.Errorf("find the community: %w", err)
	}

	exempt, err := runs(ctx, community, msg)
	if err != nil || exempt {
		return true, err
	}

	err = chat.Delete(ctx)
	if err != nil {
		return true, fmt.Errorf("remove spam: %w", err)
	}

	// The message is gone, so what fails from here on must not let it through.
	err = f.punish(ctx, community, chat, msg, reason)
	if err != nil {
		f.log.ErrorContext(ctx, "punishing spam failed", "chat", msg.Chat, "user", msg.User, "error", err)
	}

	return false, nil
}

// kept counts a message that was let through towards its author no longer being
// a newcomer.
func (f *filter) kept(ctx context.Context, msg messaging.Message) error {
	if msg.Edited {
		return nil
	}

	return f.store.keep(ctx, msg.Community, msg.User)
}

// runs reports whether the author of msg runs the community.
func runs(ctx context.Context, community messaging.Community, msg messaging.Message) (bool, error) {
	err := community.Authorize(ctx, msg.Community, msg.User, messaging.ManageCommunity, "")

	if _, ok := errors.AsType[*messaging.RefusalError](err); ok {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("check who wrote it: %w", err)
	}

	return true, nil
}

// punish records the removal of msg, and removes its author on the last strike.
func (f *filter) punish(
	ctx context.Context, community messaging.Community, chat *messaging.Chat, msg messaging.Message, reason string,
) error {
	err := f.store.record(ctx, removal{
		community: msg.Community, user: msg.User, name: author(msg), reason: reason, text: msg.Text, at: msg.Time,
	})
	if err != nil {
		return err
	}

	count, err := f.store.removals(ctx, msg.Community, msg.User, msg.Time.Add(-strikeWindow))
	if err != nil || count < strikes {
		return err
	}

	err = expel(ctx, community, msg.Community, msg.User, reason)
	if err != nil {
		return err
	}

	err = chat.Send(ctx, "I removed "+author(msg)+" for spam.")
	if err != nil {
		return fmt.Errorf("tell the chat: %w", err)
	}

	return nil
}

// expel bans user where the service has bans, and kicks them elsewhere.
func expel(ctx context.Context, community messaging.Community, place, user messaging.Address, reason string) error {
	reason = "spam: " + reason

	if bans, ok := community.(messaging.Bans); ok {
		err := bans.Ban(ctx, place, user, reason)
		if err != nil {
			return fmt.Errorf("ban: %w", err)
		}

		return nil
	}

	err := community.Kick(ctx, place, user, reason)
	if err != nil {
		return fmt.Errorf("kick: %w", err)
	}

	return nil
}

func author(msg messaging.Message) string {
	if msg.PushName != "" {
		return msg.PushName
	}

	return msg.Account
}

// normalize makes two writings of one text equal.
func normalize(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}
