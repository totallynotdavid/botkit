// Command assistant answers whoever tags it in a group chat, with Claude.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

func main() {
	botkit.Main(newBot())
}

func newBot() botkit.Bot {
	return botkit.Bot{
		Name:      "assistant",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
		Modules:   []module.New{newAssistant},
	}
}
