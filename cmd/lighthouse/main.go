// Command lighthouse runs a game of hidden roles in group chats.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/lighthouse"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

func main() {
	botkit.Main(botkit.Bot{
		Name:      "lighthouse",
		Platforms: []messaging.Platform{discord.Platform(), telegram.Platform(), whatsapp.Platform()},
		Modules:   []module.New{lighthouse.New},
	})
}
