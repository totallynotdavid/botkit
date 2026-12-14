// Package cli is the command line every bot binary shares. A binary describes
// its bot with a [Command] and calls [Main]:
//
//	<name> [run]          run the bot
//	<name> --repl [--owner]
//	                      chat with the bot through an in-memory transport
//	<name> user add <user> [--rank <rank>] | remove <user> | list
//	                      register the users of a bot with ranks
//	<name> group add <group> | remove <group> | list
//	                      register the groups of a bot with groups
//
// Each [Platform] of the bot adds subcommands, such as linking an account, and
// so does the bot with [Command.Subcommands].
//
// The exit status is 0 after SIGINT or SIGTERM, 78 when the bot's session ended
// and needs the operator, 1 for any other failure and 2 for bad usage.
package cli

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

// runName is the subcommand a command line without one means.
const runName = "run"

// Command is what makes one binary its bot. Everything else, from the
// subcommands to the store and the shutdown, is the same for all.
type Command struct {
	// Name is the binary's name, which its messages start with.
	Name string
	// Platforms are the messaging services the bot can run on, at least one. The
	// operator picks among them with BOTKIT_PLATFORMS; the first is the default.
	Platforms []messaging.Platform
	// Community makes the bot manage the communities it is in, so it reads every
	// group message, and the offline REPL plays in a made-up community.
	Community bool
	// Ranks are the ranks the bot's users hold besides owner. A bot with ranks
	// decides by rank what each user may run, and gains the user subcommands.
	Ranks []auth.Rank
	// Groups makes the bot answer messages sent in groups, and gains the group
	// subcommands to register them.
	Groups bool
	// HTTP lets the bot answer requests with Built.Hooks. The operator turns it
	// on with BOTKIT_HTTP_ADDR.
	HTTP bool
	// RateLimit is the bot's own default for the rate-limit settings, which the
	// BOTKIT_RATE_LIMIT_* keys still override. The zero value keeps the shared
	// default.
	RateLimit config.RateLimit
	// Subcommands are the bot's own tasks for the operator, beside run and the
	// platforms'.
	Subcommands []messaging.Subcommand
	// Store changes how every subcommand opens the store. Nil for a bot that
	// runs; tests set sqlite.WithoutSync.
	Store []sqlite.Option
	// Configure reads the bot's own settings from env, together with the shared
	// ones, so one error names every bad key before anything is opened. It
	// returns the function that builds the bot once the store is open.
	Configure func(env *config.Env) Build
}

// Build makes the bot's app over the open database. users has the ranks of
// Command.Ranks.
type Build func(ctx context.Context, database *sql.DB, users *auth.Service, log *slog.Logger) (Built, error)

// Built is what a bot supplies to run.
type Built struct {
	App messaging.App
	// Jobs are what the bot does on its own while it runs.
	Jobs []module.Job
	// Hooks are the requests of other programs it answers, when Command.HTTP is
	// set.
	Hooks []module.Hook
	// Close releases what the app holds, after the last job and request have
	// finished. Nil when it holds nothing.
	Close func() error
}

// settings is everything the bot reads from the environment, beside what its
// Command fixes.
type settings struct {
	shared config.Shared
	// platforms are all the bot lists, and links the ones it runs on.
	platforms messaging.Platforms
	links     []link
	store     []sqlite.Option
	ranks     []auth.Rank
	community bool
	groups    bool
	http      config.HTTP
	build     Build
}

// readSettings reads the environment. It fails naming every bad key.
func readSettings(cmd Command, env *config.Env) (settings, error) {
	cfg := read(cmd, env)

	err := env.Err()
	if err != nil {
		return settings{}, fmt.Errorf("configuration: %w", err)
	}

	return cfg, nil
}

// read reads every setting of cmd from env. Callers inspect env.Err for
// malformed values.
func read(cmd Command, env *config.Env) settings {
	defaults := config.DefaultShared()
	if cmd.RateLimit != (config.RateLimit{}) {
		defaults.RateLimit = cmd.RateLimit
	}

	all := messaging.Platforms(cmd.Platforms)

	cfg := settings{
		shared:    env.Shared(defaults, all.ParseUser, all.ParseChat),
		platforms: all,
		links:     links(all, env),
		store:     cmd.Store,
		ranks:     cmd.Ranks,
		community: cmd.Community,
		groups:    cmd.Groups || cmd.Community,
		build:     cmd.Configure(env),
	}

	if cmd.HTTP {
		cfg.http = env.HTTP()
	}

	return cfg
}

// Describe lists every setting cmd reads, shared ones included, with the
// default cmd uses for each. It reads an empty environment, where no setting
// can be malformed.
func Describe(cmd Command) []config.Entry {
	env := config.New(func(string) (string, bool) { return "", false })

	read(cmd, env)

	return env.Entries()
}

// Main runs cmd as the process: it parses the subcommand from os.Args, stops
// the bot on SIGINT and SIGTERM, and exits with the status of the subcommand.
func Main(cmd Command) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	status := Execute(ctx, cmd, os.Args[1:], os.Stdout)

	stop()
	os.Exit(status)
}

// Execute runs the subcommand args name, as Main does for os.Args, and returns
// the exit status. The result of an operator subcommand goes to out.
func Execute(ctx context.Context, cmd Command, args []string, out io.Writer) int {
	if len(args) > 0 && args[0] == "--repl" {
		return replCommand(ctx, cmd, args[1:])
	}

	name, rest := runName, args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, rest = args[0], args[1:]
	}

	if name == runName {
		return runCommand(ctx, cmd, rest)
	}

	all := subcommands(cmd)

	index := slices.IndexFunc(all, func(sub messaging.Subcommand) bool { return sub.Name == name })
	if index < 0 {
		names := []string{runName}
		for _, sub := range all {
			names = append(names, sub.Name)
		}

		fmt.Fprintf(os.Stderr, "%s: unknown command %q; want one of %s\n", cmd.Name, name, strings.Join(names, ", "))

		return ExitUsage
	}

	return subcommandCommand(ctx, cmd, all[index], rest, out)
}

func replCommand(ctx context.Context, cmd Command, args []string) int {
	flags := flag.NewFlagSet(cmd.Name+" --repl", flag.ContinueOnError)
	owner := flags.Bool("owner", false, "run as the configured owner")

	err := flags.Parse(args)
	if err != nil || flags.NArg() > 0 {
		return ExitUsage
	}

	cfg, log, err := setup(cmd)
	if err != nil {
		fmt.Fprintln(os.Stderr, cmd.Name+" REPL:", err)

		return ExitFailure
	}

	err = repl(ctx, cfg, log, os.Stdin, os.Stdout, replOptions{owner: *owner})
	if err != nil {
		log.ErrorContext(ctx, cmd.Name+" REPL failed", "error", err)

		return ExitStatus(ctx, err)
	}

	return ExitOK
}

func runCommand(ctx context.Context, cmd Command, args []string) int {
	flags := flag.NewFlagSet(cmd.Name+" "+runName, flag.ContinueOnError)

	err := flags.Parse(args)
	if err != nil || flags.NArg() > 0 {
		return ExitUsage
	}

	cfg, log, err := setup(cmd)
	if err != nil {
		fmt.Fprintln(os.Stderr, cmd.Name+":", err)

		return ExitFailure
	}

	err = run(ctx, cfg, log, join(cfg.links))

	status := ExitStatus(ctx, err)
	if status == ExitFailure {
		log.ErrorContext(ctx, cmd.Name+" bot failed", "error", err)
	}

	return status
}

// setup reads the environment and builds the one logger, which writes to
// stderr at BOTKIT_LOG_LEVEL.
func setup(cmd Command) (settings, *slog.Logger, error) {
	cfg, err := readSettings(cmd, config.FromEnviron())
	if err != nil {
		return settings{}, nil, err
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.shared.LogLevel}))

	return cfg, log, nil
}
