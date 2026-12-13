package discord

import (
	disgobot "github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
)

// UseServer makes the client talk to a local server instead of Discord.
func (c *Client) UseServer(url string) {
	c.options = []disgobot.ConfigOpt{
		disgobot.WithRestClientConfigOpts(rest.WithURL(url)),
		disgobot.WithGatewayConfigOpts(gateway.WithCompression(gateway.CompressionNone)),
	}
}
