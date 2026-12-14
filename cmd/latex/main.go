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
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/latex"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

const userRankLevel = 100

func main() {
	cli.Main(botCommand())
}

func botCommand() cli.Command {
	return cli.Command{
		Name:      "latex",
		Platforms: []messaging.Platform{whatsapp.Platform(), discord.Platform()},
		Ranks: []auth.Rank{{
			Name:        "user",
			Level:       userRankLevel,
			Commands:    []string{"help", "latex"},
			Description: "Basic user access",
		}},
		Groups:    true,
		Configure: configure,
	}
}

func configure(env *config.Env) cli.Build {
	cfg := latex.ConfigFromEnv(env)

	prefix := env.String(config.KeyPrefix, "!")

	return func(ctx context.Context, database *sql.DB, users *auth.Service, log *slog.Logger) (cli.Built, error) {
		owns := func(ctx context.Context, user messaging.Address) (bool, error) {
			return users.IsOwner(ctx, string(user))
		}
		host := module.Host{Database: database, Log: log, Prefix: prefix, Owns: owns}

		built, err := module.Build(ctx, host, latex.Module(cfg))
		if err != nil {
			return cli.Built{}, fmt.Errorf("set up the latex bot: %w", err)
		}

		return cli.Built{App: built.App, Jobs: built.Jobs, Hooks: built.Hooks, Close: built.Close}, nil
	}
}
