package discord

import (
	"context"
	"fmt"

	"github.com/disgoorg/disgo/rest"

	"github.com/totallynotdavid/botkit/messaging"
)

// DeleteChat deletes a channel with all its messages.
func (c *Client) DeleteChat(ctx context.Context, community, chat messaging.Address) error {
	server, err := c.guild(community)
	if err != nil {
		return err
	}

	channel, err := parseID(chat)
	if err != nil {
		return err
	}

	err = server.client.Rest.DeleteChannel(channel, rest.WithCtx(ctx))

	switch {
	case err == nil, hasCode(err, rest.JSONErrorCodeUnknownChannel):
		return nil
	case hasCode(err, rest.JSONErrorCodeLackPermissionsToPerformAction, rest.JSONErrorCodeMissingAccess):
		return messaging.Deny("Discord doesn't let me do that here. Check my role and its permissions.")
	case hasCode(err, rest.JSONErrorCodeCannotDeleteChannelRequiredForCommunity):
		return messaging.Refuse("This server needs that channel for its rules or its updates. " +
			"Choose another one in the server's settings first.")
	default:
		return fmt.Errorf("delete channel: %w", err)
	}
}
