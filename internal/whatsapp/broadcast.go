package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// KeyChannels is the environment key of the WhatsApp channels the bot may post
// in.
const KeyChannels = "BOTKIT_WHATSAPP_CHANNELS"

// ErrInvalidChannel is wrapped by the error for text that is not the link of a
// WhatsApp channel.
var ErrInvalidChannel = errors.New("not the link of a WhatsApp channel")

var errImageInChannel = errors.New("images in a WhatsApp channel are not supported")

// channelLink matches what "Copy link" gives for a channel. The group is the
// channel's invite code, which whatsmeow calls a newsletter's.
var channelLink = regexp.MustCompile(`^(?:https?://)?(?:www\.)?whatsapp\.com/channel/([0-9A-Za-z]+)/?(?:\?.*)?$`)

// newsletters is the part of WhatsApp that reads channels.
type newsletters interface {
	GetNewsletterInfo(ctx context.Context, channel types.JID) (*types.NewsletterMetadata, error)
	GetNewsletterInfoWithInvite(ctx context.Context, invite string) (*types.NewsletterMetadata, error)
}

// parseChannel reads a channel's invite code from its link.
func parseChannel(link string) (string, error) {
	match := channelLink.FindStringSubmatch(link)
	if match == nil {
		return "", fmt.Errorf("%w: %q", ErrInvalidChannel, link)
	}

	return match[1], nil
}

// FindBroadcast finds a WhatsApp channel by its link. WhatsApp does not say
// whether another account administers a channel, so the operator lists the
// channels that the admins of a community may post in.
func (c *Client) FindBroadcast(ctx context.Context, ref string) (bot.Entity, error) {
	invite, err := parseChannel(ref)
	if err != nil {
		return bot.Entity{}, bot.Refuse("That is not the link of a WhatsApp channel.")
	}

	// Asked before WhatsApp is, so nobody makes the bot look up other channels.
	if !slices.Contains(c.channels, invite) {
		return bot.Entity{}, errUnlistedChannel()
	}

	info, err := c.newsletters.GetNewsletterInfoWithInvite(ctx, invite)
	if err != nil {
		return bot.Entity{}, fmt.Errorf("look up channel %s: %w", invite, err)
	}

	// The answer to an invite leaves out the account's own role.
	err = c.checkChannel(ctx, info.ID)
	if err != nil {
		return bot.Entity{}, err
	}

	name := info.ThreadMeta.Name.Text

	return bot.Entity{Address: bot.Address(info.ID.String()), Name: name, Mention: "the channel " + name}, nil
}

// checkChannel refuses a channel the operator did not list, or one that the
// bot's account does not administer.
func (c *Client) checkChannel(ctx context.Context, channel types.JID) error {
	info, err := c.newsletters.GetNewsletterInfo(ctx, channel)
	if err != nil {
		return fmt.Errorf("read channel %s: %w", channel, err)
	}

	if !slices.Contains(c.channels, info.ThreadMeta.InviteCode) {
		return errUnlistedChannel()
	}

	if info.ViewerMeta == nil ||
		(info.ViewerMeta.Role != types.NewsletterRoleOwner && info.ViewerMeta.Role != types.NewsletterRoleAdmin) {
		return bot.Refuse("My account must be an admin of that channel first.")
	}

	return nil
}

func errUnlistedChannel() error {
	return bot.Deny("I may not post in that channel. Whoever runs me can allow it with `%s`.", KeyChannels)
}
