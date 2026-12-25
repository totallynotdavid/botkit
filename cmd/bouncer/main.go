// Command bouncer keeps spam out of group chats and helps admins moderate them.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/moderation"
	"github.com/risinghq/botkit/features/spam"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

func main() {
	botkit.Main(botkit.Bot{
		Name:      "bouncer",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
		Modules:   []module.New{spam.New, moderation.New},
		Site:      true,
	})
}
