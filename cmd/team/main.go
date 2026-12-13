// Command team is the bot that tells the people of a company what they have to
// do. A manager gives tasks from the chat, and other programs give them over
// HTTP.
//
//	team [run]                      run the bot
//	team pair [--phone +<digits>]   link a WhatsApp account
//
// Its exit statuses are those of package cli.
package main

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/team"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
)

func main() {
	cli.Main(botCommand())
}

func botCommand() cli.Command {
	return cli.Command{
		Name:      "team",
		Platforms: []cli.Platform{discord.Platform(), whatsapp.Platform()},
		Community: true,
		HTTP:      true,
		RateLimit: team.DefaultRateLimit(),
		Configure: configure,
	}
}

func configure(env *config.Env) cli.Build {
	cfg := team.ConfigFromEnv(env)

	return func(ctx context.Context, database *sql.DB, _ *auth.Service, log *slog.Logger) (cli.Built, error) {
		return team.New(ctx, module.Host{Database: database, Log: log}, cfg)
	}
}
