// Command assistant is a bot that answers whoever tags it, with Claude.
package main

import (
	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

func main() {
	botkit.Main(newBot())
}

func newBot() botkit.Bot {
	return botkit.Bot{
		Name:      "assistant",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform()},
		Modules:   []module.New{newAssistant},
	}
}
