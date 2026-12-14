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
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/flow"
	"github.com/totallynotdavid/botkit/internal/flow/fsm"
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

func configure(env *config.Env) cli.Build {
	cfg := flow.ConfigFromEnv(env)

	return func(ctx context.Context, database *sql.DB, _ *auth.Service, log *slog.Logger) (cli.Built, error) {
		actions := flow.NewActions(cfg.VoucherDir)

		definition, err := load(cfg.File, actions)
		if err != nil {
			return cli.Built{}, err
		}

		store, err := flow.NewStore(ctx, database)
		if err != nil {
			return cli.Built{}, fmt.Errorf("set up flow store: %w", err)
		}

		app := flow.New(definition, store, actions, cfg, log)

		return cli.Built{App: app, Jobs: []module.Job{followUpJob(app)}}, nil
	}
}

// followUpJob writes to the users who asked to hear from the bot again. The app
// decides who is due; the job only wakes it.
func followUpJob(app *flow.App) module.Job {
	return module.Job{
		Name:  "follow-up",
		Every: time.Hour,
		Run: func(ctx context.Context, transport messaging.Transport, now time.Time) error {
			_, err := app.FollowUp(ctx, transport, now)
			if err != nil {
				return fmt.Errorf("follow up: %w", err)
			}

			return nil
		},
	}
}

// load reads the flow file at path, or returns the selected built-in flow when
// path is empty. A path that cannot be loaded is an error, so a typo in
// FLOW_FILE never serves a built-in flow to real users.
func load(path string, actions *flow.Actions) (*fsm.Flow, error) {
	if path == "" {
		definition, err := fsm.EngagingExample(actions.Knows)
		if err != nil {
			return nil, fmt.Errorf("load built-in flow: %w", err)
		}

		return definition, nil
	}

	definition, err := fsm.Load(path, actions.Knows)
	if err != nil {
		return nil, fmt.Errorf("load %s %q: %w", flow.KeyFile, path, err)
	}

	return definition, nil
}
