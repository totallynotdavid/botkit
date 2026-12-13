// Package discord lets a bot run on Discord, signed in as a bot user.
package discord

import (
	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/internal/discord"
)

// Platform is Discord. The operator sets DISCORD_TOKEN.
func Platform() botkit.Platform {
	return discord.Platform()
}
