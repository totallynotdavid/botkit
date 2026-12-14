package discord

import (
	disgobot "github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgo/voice"
	"github.com/disgoorg/snowflake/v2"
)

// UseServer makes the client talk to a local server instead of Discord.
func (c *Client) UseServer(url string) {
	c.options = append(c.options,
		disgobot.WithRestClientConfigOpts(rest.WithURL(url)),
		disgobot.WithGatewayConfigOpts(gateway.WithCompression(gateway.CompressionNone)),
	)
}

// UseVoice makes the client join calls over the connections that create
// returns. A connection calls remove when it ends.
func (c *Client) UseVoice(create func(remove func()) voice.Conn) {
	c.options = append(c.options, disgobot.WithVoiceManagerConfigOpts(voice.WithConnCreateFunc(
		func(_, _ snowflake.ID, _ voice.StateUpdateFunc, remove func(), _ ...voice.ConnConfigOpt) voice.Conn {
			return create(remove)
		},
	)))
}
