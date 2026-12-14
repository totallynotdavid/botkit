package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// subcommands are all the subcommands cmd has: its platforms', then the bot's
// own.
func subcommands(cmd Command) []messaging.Subcommand {
	var all []messaging.Subcommand
	for _, platform := range cmd.Platforms {
		all = append(all, platform.Subcommands...)
	}

	return append(all, cmd.Subcommands...)
}

func subcommandCommand(ctx context.Context, cmd Command, sub messaging.Subcommand, args []string, out io.Writer) int {
	if sub.Check != nil {
		err := sub.Check(args)
		if err != nil {
			return subcommandStatus(cmd, sub, err)
		}
	}

	cfg, log, err := setup(cmd)
	if err != nil {
		fmt.Fprintln(os.Stderr, cmd.Name+":", err)

		return ExitFailure
	}

	return subcommandStatus(cmd, sub, runSubcommand(ctx, cfg, sub, args, log, out))
}

// subcommandStatus reports err to the operator and returns the exit status for
// it.
func subcommandStatus(cmd Command, sub messaging.Subcommand, err error) int {
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, messaging.ErrUsage):
		fmt.Fprintf(os.Stderr, "%s %s: %v\nusage: %s %s %s\n", cmd.Name, sub.Name, err, cmd.Name, sub.Name, sub.Usage)

		return ExitUsage
	default:
		fmt.Fprintf(os.Stderr, "%s %s: %v\n", cmd.Name, sub.Name, err)

		return ExitFailure
	}
}

func runSubcommand(ctx context.Context, cfg settings, sub messaging.Subcommand, args []string, log *slog.Logger, out io.Writer) (err error) {
	open := sqlite.OpenExisting
	if sub.CreatesStore {
		open = sqlite.Open
	}

	database, err := open(ctx, cfg.shared.Store, cfg.store...)
	if errors.Is(err, sqlite.ErrNoStore) {
		return fmt.Errorf("open store: %w; run the command in the bot's working directory or with its %s", err, config.KeyStore)
	}

	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}

	defer func() { err = errors.Join(err, database.Close()) }()

	operator := messaging.Operator{Database: database, Log: log, Out: out, Platforms: cfg.platforms}

	return sub.Run(ctx, operator, args)
}
