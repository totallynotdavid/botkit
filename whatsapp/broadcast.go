package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/risinghq/botkit/messaging"
)

// KeyChannels is the environment key of the WhatsApp channels the bot may post
// in.
const KeyChannels = "BOTKIT_WHATSAPP_CHANNELS"

// ErrInvalidChannel is wrapped by the error for text that is not the link of a
// WhatsApp channel.
var ErrInvalidChannel = errors.New("not the link of a WhatsApp channel")

var (
	errImageInChannel   = errors.New("images in a WhatsApp channel are not supported")
	errStickerInChannel = errors.New("stickers in a WhatsApp channel are not supported")
	errAudioInChannel   = errors.New("audio in a WhatsApp channel are not supported")
	errFileInChannel    = errors.New("files in a WhatsApp channel are not supported")
)

// channelLink matches what "Copy link" gives for a channel. The group is the
// channel's invite code, which whatsmeow calls a newsletter's.
var channelLink = regexp.MustCompile(`^(?:https?://)?(?:www\.)?whatsapp\.com/channel/([0-9A-Za-z]+)/?(?:\?.*)?$`)

// newsletters is the part of WhatsApp that makes, reads and deletes channels.
type newsletters interface {
	CreateNewsletter(
		ctx context.Context, params whatsmeow.CreateNewsletterParams,
	) (*types.NewsletterMetadata, error)
	GetNewsletterInfo(ctx context.Context, channel types.JID) (*types.NewsletterMetadata, error)
	GetNewsletterInfoWithInvite(ctx context.Context, invite string) (*types.NewsletterMetadata, error)
	DeleteNewsletter(ctx context.Context, channel types.JID) error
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
func (c *Client) FindBroadcast(ctx context.Context, ref string) (messaging.Broadcast, error) {
	invite, err := parseChannel(ref)
	if err != nil {
		return messaging.Broadcast{}, messaging.Refuse("That is not the link of a WhatsApp channel.")
	}

	// Asked before WhatsApp is, so nobody makes the bot look up other channels.
	own, err := c.mayPostIn(ctx, invite)
	if err != nil {
		return messaging.Broadcast{}, err
	}

	info, err := c.newsletters.GetNewsletterInfoWithInvite(ctx, invite)
	if err != nil {
		return messaging.Broadcast{}, fmt.Errorf("look up channel %s: %w", invite, err)
	}

	// The answer to an invite leaves out the account's own role.
	err = c.checkChannel(ctx, info.ID)
	if err != nil {
		return messaging.Broadcast{}, err
	}

	name := info.ThreadMeta.Name.Text

	return messaging.Broadcast{
		Entity: messaging.Entity{Address: messaging.Address(info.ID.String()), Name: name, Mention: "the channel " + name},
		Own:    own,
	}, nil
}

// checkChannel refuses a channel the bot may not post in, or one that its
// account does not administer.
func (c *Client) checkChannel(ctx context.Context, channel types.JID) error {
	info, err := c.newsletters.GetNewsletterInfo(ctx, channel)
	if err != nil {
		return fmt.Errorf("read channel %s: %w", channel, err)
	}

	_, err = c.mayPostIn(ctx, info.ThreadMeta.InviteCode)
	if err != nil {
		return err
	}

	if info.ViewerMeta == nil ||
		(info.ViewerMeta.Role != types.NewsletterRoleOwner && info.ViewerMeta.Role != types.NewsletterRoleAdmin) {
		return messaging.Refuse("My account must be an admin of that channel first.")
	}

	return nil
}

// mayPostIn refuses a channel that the operator did not list and the bot did not
// make. own is true when only the second allows it.
func (c *Client) mayPostIn(ctx context.Context, invite string) (own bool, err error) {
	if slices.Contains(c.channels, invite) {
		return false, nil
	}

	own, err = c.made.hasChannel(ctx, invite)
	if err != nil {
		return false, err
	}

	if !own {
		return false, messaging.Deny("I may not post in that channel. Whoever runs me can allow it with `%s`.", KeyChannels)
	}

	return true, nil
}
