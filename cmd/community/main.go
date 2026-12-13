// Command community is the Discord bot that helps run a server: it greets
// members, lets them pick roles, helps moderators and posts on a schedule.
//
//	community [run]      run the bot
//
// Its exit statuses are those of package cli.
package main

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/community"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/internal/module"
)

func main() {
	cli.Main(botCommand())
}

func botCommand() cli.Command {
	return cli.Command{
		Name:      "community",
		Platforms: []cli.Platform{discord.Platform()},
		Community: true,
		RateLimit: community.DefaultRateLimit(),
		Configure: configure,
	}
}

func configure(env *config.Env) cli.Build {
	cfg := community.ConfigFromEnv(env)

	return func(ctx context.Context, database *sql.DB, _ *auth.Service, log *slog.Logger) (cli.Built, error) {
		return community.New(ctx, module.Host{Database: database, Log: log}, cfg)
	}
}
