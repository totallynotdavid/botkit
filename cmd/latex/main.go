// Command latex is the bot that renders LaTeX equations, on WhatsApp, Discord
// or both.
//
//	latex [run]          run the bot
//	latex pair [--phone +<digits>]
//	                     link the bot to a WhatsApp account
//
// Its exit statuses are those of package cli.
package main

import (
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/latex"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

func main() {
	cli.Main(botCommand())
}

func botCommand() cli.Command {
	return cli.Command{
		Name:      "latex",
		Platforms: []messaging.Platform{whatsapp.Platform(), discord.Platform()},
		Configure: configure,
	}
}

func configure(env *config.Env) cli.Setup {
	return cli.Setup{
		Modules: []module.New{latex.Module(latex.ConfigFromEnv(env))},
		Prefix:  env.String(config.KeyPrefix, "!"),
	}
}
