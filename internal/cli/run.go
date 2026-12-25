package cli

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/risinghq/botkit/internal/bot"
	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/ratelimit"
	"github.com/risinghq/botkit/internal/sqlite"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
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
	ready, err := prepare(ctx, cfg, log)
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, ready.close()) }()

	client, err := open(ctx, ready.database, log)
	if err != nil {
		return fmt.Errorf("set up connection: %w", err)
	}

	return runBot(ctx, client, ready.built, ready.limiter, cfg, log)
}

type prepared struct {
	database *sql.DB
	built    module.Built
	// limiter is nil for a bot whose modules limit its users.
	limiter *ratelimit.Limiter
}

func (p prepared) close() error {
	return errors.Join(p.built.Close(), p.database.Close())
}

func prepare(ctx context.Context, cfg settings, log *slog.Logger) (prepared, error) {
	database, err := sqlite.Open(ctx, cfg.shared.Store, cfg.store...)
	if err != nil {
		return prepared{}, fmt.Errorf("open store: %w", err)
	}

	built, err := module.Build(ctx, host(cfg, database, log), cfg.setup.Modules...)
	if err != nil {
		return prepared{}, errors.Join(fmt.Errorf("set up the bot: %w", err), database.Close())
	}

	if cfg.ownLimits {
		return prepared{database: database, built: built}, nil
	}

	limiter, err := ratelimit.NewLimiter(cfg.shared.RateLimit.Requests, cfg.shared.RateLimit.Period, cfg.shared.RateLimit.Cooldown)
	if err != nil {
		return prepared{}, errors.Join(fmt.Errorf("set up rate limit: %w", err), built.Close(), database.Close())
	}

	return prepared{database: database, built: built, limiter: limiter}, nil
}

// host is what cfg and the open store give the modules.
func host(cfg settings, database *sql.DB, log *slog.Logger) module.Host {
	return module.Host{
		URL:      cfg.http.URL,
		Password: cfg.http.Password,
		Database: database,
		Log:      log,
		Prefix:   cmp.Or(cfg.setup.Prefix, defaultPrefix),
		Commands: cfg.setup.Commands,
		Speech:   cfg.setup.Speech,
		TTS:      cfg.setup.TTS,
		Site:     cfg.site,
		Env:      module.NewEnv(cfg.lookup),
		Owns: func(_ context.Context, user messaging.Address) (bool, error) {
			return slices.Contains(cfg.shared.Owners, user), nil
		},
	}
}

// runBot runs the bot, its jobs and its hooks. The jobs and the hooks stop
// before it returns, so none uses the store after run closes it.
func runBot(ctx context.Context, client messaging.Transport, built module.Built, limiter *ratelimit.Limiter, cfg settings, log *slog.Logger) error {
	runtime := bot.New(client, built.App, log, bot.Options{
		OwnMessages: cfg.shared.OwnMessages,
		AllowOnly:   cfg.shared.AllowOnly,
		Chats:       cfg.shared.Chats,
		Limiter:     limiter,
		MaxInFlight: cfg.shared.MaxInFlight,
		AfterFunc:   cfg.afterFunc,
	})

	stopListening, err := listen(ctx, cfg.http, requestHandler(client, built, cfg, log), log)
	if err != nil {
		return err
	}

	jobCtx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()

	waitForJobs := cfg.startJobs(jobCtx, client, built, log)

	err = runtime.Run(ctx)

	stopListening()
	stopJobs()
	waitForJobs()

	return err //nolint:wrapcheck // ExitStatus reads the runtime's own errors.
}
