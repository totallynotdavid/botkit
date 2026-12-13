package hub

import (
	"context"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
)

func (h *Hub) FindMember(ctx context.Context, community bot.Address, ref string) (bot.Entity, error) {
	return h.find(community, func(in bot.Community) (bot.Entity, error) { return in.FindMember(ctx, community, ref) })
}

func (h *Hub) FindRole(ctx context.Context, community bot.Address, ref string) (bot.Entity, error) {
	return h.find(community, func(in bot.Community) (bot.Entity, error) { return in.FindRole(ctx, community, ref) })
}

func (h *Hub) FindChannel(ctx context.Context, community bot.Address, ref string) (bot.Entity, error) {
	return h.find(community, func(in bot.Community) (bot.Entity, error) { return in.FindChannel(ctx, community, ref) })
}

func (h *Hub) Authorize(ctx context.Context, community, actor bot.Address, action bot.Action, target bot.Address) error {
	return h.manage(community, func(in bot.Community) error { return in.Authorize(ctx, community, actor, action, target) })
}

func (h *Hub) GiveRole(ctx context.Context, community, member, role bot.Address) error {
	return h.manage(community, func(in bot.Community) error { return in.GiveRole(ctx, community, member, role) })
}

func (h *Hub) TakeRole(ctx context.Context, community, member, role bot.Address) error {
	return h.manage(community, func(in bot.Community) error { return in.TakeRole(ctx, community, member, role) })
}

func (h *Hub) TimeOut(ctx context.Context, community, member bot.Address, until time.Time, reason string) error {
	return h.manage(community, func(in bot.Community) error { return in.TimeOut(ctx, community, member, until, reason) })
}

func (h *Hub) Kick(ctx context.Context, community, member bot.Address, reason string) error {
	return h.manage(community, func(in bot.Community) error { return in.Kick(ctx, community, member, reason) })
}

func (h *Hub) find(community bot.Address, call func(bot.Community) (bot.Entity, error)) (bot.Entity, error) {
	var found bot.Entity

	err := h.manage(community, func(in bot.Community) error {
		var err error

		found, err = call(in)

		return err
	})

	return found, err
}

// manage runs call on the platform that has community. It returns
// bot.ErrNoCommunity when that platform cannot manage one.
func (h *Hub) manage(community bot.Address, call func(bot.Community) error) error {
	return h.through(community, func(on bot.Transport) error {
		in, ok := on.(bot.Community)
		if !ok {
			return fmt.Errorf("manage %s: %w", community, bot.ErrNoCommunity)
		}

		return call(in)
	})
}
