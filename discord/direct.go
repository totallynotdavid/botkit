package discord

import (
	"context"
	"fmt"

	"github.com/disgoorg/disgo/rest"

	"github.com/risinghq/botkit/messaging"
)

// DirectChat is the channel between the bot and user.
func (c *Client) DirectChat(ctx context.Context, user messaging.Address) (messaging.Address, error) {
	disgo, err := c.connected()
	if err != nil {
		return "", err
	}

	id, err := parseID(user)
	if err != nil {
		return "", err
	}

	channel, err := disgo.Rest.CreateDMChannel(id, rest.WithCtx(ctx))
	if err != nil {
		return "", fmt.Errorf("open the direct channel of %s: %w", user, err)
	}

	return address(channel.ID()), nil
}
