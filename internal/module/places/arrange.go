package places

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

const day = 24 * time.Hour

func (p *places) arrange(ctx context.Context, req module.Request) error {
	change, name := module.CutWord(req.Args)
	if change == "" {
		return p.list(ctx, req)
	}

	if name == "" {
		return req.Incomplete()
	}

	switch strings.ToLower(change) {
	case add:
		return p.add(ctx, req, name)
	case remove:
		return p.remove(ctx, req, name)
	default:
		return req.Incomplete()
	}
}

func (*places) list(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	channels, err := req.Channels()
	if err != nil {
		return err
	}

	chats, err := channels.ListChannels(ctx, req.Message.Community)
	if err != nil {
		return fmt.Errorf("list the places: %w", err)
	}

	var text strings.Builder

	text.WriteString("I am in these places:")

	for _, chat := range chats {
		text.WriteString("\n• " + chat.Mention)
	}

	return req.Reply(ctx, "%s", text.String())
}

// add moves a group that already exists into the community of the request.
func (p *places) add(ctx context.Context, req module.Request, name string) error {
	linker, err := chatLinker(ctx, req)
	if err != nil {
		return err
	}

	chat, err := linker.LinkChat(ctx, req.Message.Community, req.Message.User, name)
	if err != nil {
		return fmt.Errorf("add a place: %w", err)
	}

	p.log.InfoContext(ctx, "place_added", "place", chat.Address, "by", req.Message.User)

	return req.Reply(ctx, "I added %s to this community. The settings from here work there now.", chat.Mention)
}

func (p *places) remove(ctx context.Context, req module.Request, name string) error {
	linker, err := chatLinker(ctx, req)
	if err != nil {
		return err
	}

	chat, err := req.Channel(ctx, name)
	if err != nil {
		return err
	}

	err = linker.UnlinkChat(ctx, req.Message.Community, chat.Address)
	if err != nil {
		return fmt.Errorf("remove a place: %w", err)
	}

	p.log.InfoContext(ctx, "place_removed", "place", chat.Address, "by", req.Message.User)

	return req.Reply(ctx, "I took %s out of this community. It keeps its members and has its own settings now.",
		chat.Mention)
}

//nolint:ireturn // the capability is an interface each transport implements.
func chatLinker(ctx context.Context, req module.Request) (messaging.ChatLinker, error) {
	err := req.Authorize(ctx, messaging.ArrangeChats, "")
	if err != nil {
		return nil, err
	}

	return req.ChatLinker()
}

func (p *places) invite(ctx context.Context, req module.Request) error {
	target := messaging.Entity{Address: req.Message.Community, Mention: "this community"}

	if req.Args != "" {
		chat, err := req.Channel(ctx, req.Args)
		if err != nil {
			return err
		}

		target = chat
	}

	err := req.Authorize(ctx, messaging.InvitePeople, target.Address)
	if err != nil {
		return err
	}

	invites, err := req.Invites()
	if err != nil {
		return err
	}

	invite, err := invites.Invite(ctx, req.Message.Community, target.Address)
	if err != nil {
		return fmt.Errorf("get a link: %w", err)
	}

	p.log.InfoContext(ctx, "invite_made", "place", target.Address, "by", req.Message.User)

	return req.Reply(ctx, "Link to %s: %s\n%s", target.Mention, invite.Link, lasts(invite.Lasts))
}

func lasts(limit time.Duration) string {
	if limit == 0 {
		return "It works until an admin resets it."
	}

	return fmt.Sprintf("It works for %d days.", int(limit/day))
}
