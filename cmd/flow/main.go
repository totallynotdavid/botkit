// Command flow is the bot that walks each user through a conversation flow, on
// WhatsApp, Discord or both.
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
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/flow"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

func main() {
	cli.Main(botCommand())
}

func botCommand() cli.Command {
	return cli.Command{
		Name:        "flow",
		Platforms:   []messaging.Platform{whatsapp.Platform(), discord.Platform()},
		RateLimit:   flow.DefaultRateLimit(),
		Subcommands: []messaging.Subcommand{handoffSubcommand()},
		Configure:   configure,
	}
}

func configure(env *config.Env) cli.Setup {
	return cli.Setup{Modules: []module.New{flow.Module(flow.ConfigFromEnv(env))}}
}
