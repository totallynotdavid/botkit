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
	"fmt"
	"log/slog"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/community"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/discord"
)

func main() {
	cli.Main(botCommand())
}

func botCommand() cli.Command {
	return cli.Command{
		Name:      "community",
		Platform:  discord.Platform(),
		RateLimit: community.DefaultRateLimit(),
		Configure: configure,
	}
}

func configure(env *config.Env) cli.Build {
	cfg := community.ConfigFromEnv(env)

	return func(ctx context.Context, database *sql.DB, _ *auth.Service, log *slog.Logger) (cli.Built, error) {
		app, err := community.New(ctx, database, cfg, log)
		if err != nil {
			return cli.Built{}, fmt.Errorf("set up the community bot: %w", err)
		}

		return cli.Built{App: app, Jobs: []cli.Job{postJob(app)}}, nil
	}
}

// postJob sends the scheduled posts. Their times have no seconds, so once a
// minute is enough.
func postJob(app *community.App) cli.Job {
	return cli.Job{
		Name:  "scheduled-posts",
		Every: time.Minute,
		Run: func(ctx context.Context, transport bot.Transport, now time.Time) error {
			err := app.SendDue(ctx, transport, now)
			if err != nil {
				return fmt.Errorf("send scheduled posts: %w", err)
			}

			return nil
		},
	}
}
