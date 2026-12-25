// Command helpdesk gives the members of a server private channels with its staff.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/moderation"
	"github.com/risinghq/botkit/features/tickets"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func main() {
	botkit.Main(botkit.Bot{
		Name:      "helpdesk",
		Platforms: []messaging.Platform{discord.Platform()},
		Modules:   []module.New{tickets.New, moderation.New},
		Site:      true,
	})
}
