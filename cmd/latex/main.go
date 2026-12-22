// Command latex is the bot that renders LaTeX equations, on WhatsApp, Discord,
// Telegram or several of them.
//
//	latex [run]          run the bot
//	latex pair [--phone +<digits>]
//	                     link the bot to a WhatsApp account
//
// Its exit statuses are those of package cli.
package main

import (
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/internal/cli"
	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/latex"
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
		Name:      "latex",
		Platforms: []messaging.Platform{whatsapp.Platform(), discord.Platform(), telegram.Platform()},
		Configure: configure,
	}
}

func configure(env *config.Env) cli.Setup {
	return cli.Setup{
		Modules: []module.New{latex.Module(latex.ConfigFromEnv(env))},
		Prefix:  env.String(config.KeyPrefix, "!"),
	}
}
