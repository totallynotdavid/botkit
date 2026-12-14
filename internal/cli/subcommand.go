package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// subcommands are all the subcommands cmd has: its platforms', the user
// and group commands for a bot that decides by rank, then the bot's own.
func subcommands(cmd Command) []messaging.Subcommand {
	var all []messaging.Subcommand
	for _, platform := range cmd.Platforms {
		all = append(all, platform.Subcommands...)
	}

	if len(cmd.Ranks) > 0 {
		all = append(all, userSubcommand(cmd.Ranks))
	}

	if cmd.Groups {
		all = append(all, groupSubcommand(cmd.Ranks))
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

// parseOperand parses the arguments of a subcommand that takes one operand
// and flags, with the operand before or after the flags. It returns the
// operand, or an error wrapping messaging.ErrUsage.
func parseOperand(flags *flag.FlagSet, args []string) (string, error) {
	flags.SetOutput(io.Discard)

	var operand string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		operand, args = args[0], args[1:]
	}

	err := flags.Parse(args)
	if err != nil {
		return "", fmt.Errorf("%w: %w", messaging.ErrUsage, err)
	}

	rest := flags.Args()
	if operand == "" && len(rest) > 0 {
		operand, rest = rest[0], rest[1:]
	}

	if len(rest) > 0 {
		return "", fmt.Errorf("%w: unexpected argument %q", messaging.ErrUsage, rest[0])
	}

	return operand, nil
}

// choose returns the action in args[0] and its arguments when it is one of
// actions. Otherwise it returns an error wrapping messaging.ErrUsage.
func choose(args []string, actions ...string) (action string, rest []string, err error) {
	if len(args) == 0 || !slices.Contains(actions, args[0]) {
		return "", nil, fmt.Errorf("%w: want one of %s", messaging.ErrUsage, strings.Join(actions, ", "))
	}

	return args[0], args[1:], nil
}
