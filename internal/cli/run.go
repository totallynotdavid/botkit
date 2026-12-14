package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/ratelimit"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// Run is the run subcommand with the environment and the logger supplied. It
// returns what the bot returned, for ExitStatus. The bot talks through what open
// returns, or through its own platforms when open is nil.
func Run(ctx context.Context, cmd Command, env *config.Env, log *slog.Logger, open messaging.OpenClient) error {
	cfg, err := readSettings(cmd, env)
	if err != nil {
		return err
	}

	if open == nil {
		open = join(cfg.links)
	}

	return run(ctx, cfg, log, open)
}

// run builds the bot from cfg and runs it until ctx is done or the bot's
// session ends.
func run(ctx context.Context, cfg settings, log *slog.Logger, open messaging.OpenClient) (err error) {
	setup, err := prepare(ctx, cfg, log)
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, setup.close()) }()

	client, err := open(ctx, setup.database, log)
	if err != nil {
		return fmt.Errorf("set up connection: %w", err)
	}

	return runBot(ctx, client, setup.built, setup.limiter, cfg, log)
}

type prepared struct {
	database *sql.DB
	users    *auth.Service
	built    Built
	limiter  *ratelimit.Limiter
}

func (p prepared) close() error {
	var err error
	if p.built.Close != nil {
		err = errors.Join(err, p.built.Close())
	}

	return errors.Join(err, p.database.Close())
}

func prepare(ctx context.Context, cfg settings, log *slog.Logger) (prepared, error) {
	database, err := sqlite.Open(ctx, cfg.shared.Store, cfg.store...)
	if err != nil {
		return prepared{}, fmt.Errorf("open store: %w", err)
	}

	users, err := auth.New(ctx, database, cfg.ranks...)
	if err != nil {
		return prepared{}, errors.Join(fmt.Errorf("set up auth: %w", err), database.Close())
	}

	err = seedOwners(ctx, users, cfg.shared.Owners, log)
	if err != nil {
		return prepared{}, errors.Join(err, database.Close())
	}

	built, err := cfg.build(ctx, database, users, log)
	if err != nil {
		return prepared{}, errors.Join(err, database.Close())
	}

	limiter, err := ratelimit.NewLimiter(cfg.shared.RateLimit.Requests, cfg.shared.RateLimit.Period, cfg.shared.RateLimit.Cooldown)
	if err != nil {
		return prepared{}, errors.Join(fmt.Errorf("set up rate limit: %w", err), closeBuilt(built), database.Close())
	}

	return prepared{database: database, users: users, built: built, limiter: limiter}, nil
}

func closeBuilt(built Built) error {
	if built.Close == nil {
		return nil
	}

	return built.Close()
}

// runBot runs the bot, its jobs and its hooks. The jobs and the hooks stop
// before it returns, so none uses the store after run closes it.
func runBot(ctx context.Context, client messaging.Transport, built Built, limiter *ratelimit.Limiter, cfg settings, log *slog.Logger) error {
	runtime := bot.New(client, built.App, log, bot.Options{
		Groups:      cfg.groups,
		OwnMessages: cfg.shared.OwnMessages,
		AllowOnly:   cfg.shared.AllowOnly,
		Chats:       cfg.shared.Chats,
		Limiter:     limiter,
		MaxInFlight: cfg.shared.MaxInFlight,
	})

	stopHooks, err := startHooks(ctx, client, built.Hooks, cfg.http, log)
	if err != nil {
		return err
	}

	jobCtx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()

	waitForJobs := startJobs(jobCtx, client, built.Jobs, log)

	err = runtime.Run(ctx)

	stopHooks()
	stopJobs()
	waitForJobs()

	return err //nolint:wrapcheck // ExitStatus reads the runtime's own errors.
}
