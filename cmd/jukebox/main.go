// Command jukebox plays music in the voice channels of a Discord server.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/jukebox"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func main() {
	botkit.Main(botkit.Bot{
		Name:      "jukebox",
		Platforms: []messaging.Platform{discord.Platform()},
		Modules:   []module.New{jukebox.New},
	})
}
