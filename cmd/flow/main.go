// Command flow is the bot that walks each user through a conversation flow, on
// WhatsApp, Discord, Telegram or several of them.
//
//	flow [run]           run the bot
//	flow pair [--phone +<digits>]
//	                     link the bot to a WhatsApp account
//	flow handoff list | clear <user>
//	                     show the users waiting for a person, or record that
//	                     a person took one over
//
// Its exit statuses are those of package cli. It answers direct messages only.
package main

import (
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/internal/cli"
	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/flow"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

func main() {
	cli.Main(botCommand())
}

func botCommand() cli.Command {
	return cli.Command{
		Name:        "flow",
		Platforms:   []messaging.Platform{whatsapp.Platform(), discord.Platform(), telegram.Platform()},
		RateLimit:   flow.DefaultRateLimit(),
		Subcommands: []messaging.Subcommand{handoffSubcommand()},
		Configure:   configure,
	}
}

func configure(env *config.Env) cli.Setup {
	return cli.Setup{Modules: []module.New{flow.Module(flow.ConfigFromEnv(env))}}
}
