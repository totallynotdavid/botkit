// Package cli is the command line every bot binary shares. A binary describes
// its bot with a [Command] and calls [Main]:
//
//	<name> [run]          run the bot
//	<name> --repl [--owner]
//	                      chat with the bot through an in-memory transport
//
// Each [Platform] of the bot adds subcommands, such as linking an account, and
// so does the bot with [Command.Subcommands].
//
// The exit status is 0 after SIGINT or SIGTERM, 78 when the bot's session ended
// and needs the operator, 1 for any other failure and 2 for bad usage.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/sqlite"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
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
	// Community makes the offline REPL play in a made-up community.
	Community bool
	// HTTP lets the bot answer requests with its modules' hooks. The operator turns it
	// on with BOTKIT_HTTP_ADDR.
	HTTP bool
	// Site serves the website of the bot at the same address.
	Site bool
	// RateLimit is the bot's own default for the rate-limit settings, which the
	// BOTKIT_RATE_LIMIT_* keys still override. The zero value keeps the shared
	// default.
	RateLimit config.RateLimit
	// OwnLimits is as in botkit.Bot.
	OwnLimits bool
	// Subcommands are the bot's own tasks for the operator, beside run and the
	// platforms'.
	Subcommands []messaging.Subcommand
	// Store changes how every subcommand opens the store. Nil for a bot that
	// runs; tests set sqlite.WithoutSync.
	Store []sqlite.Option
	// StartJobs runs the jobs of built until ctx is done, and returns how to wait
	// for them. Nil runs each on its own ticker; tests run them by hand, and open
	// the pages.
	StartJobs func(ctx context.Context, client messaging.Transport, built module.Built, log *slog.Logger) (wait func())
	// AfterFunc is the timer of the questions a module asks, as bot.Options has
	// it. Nil is time.AfterFunc.
	AfterFunc func(d time.Duration, f func()) (stop func() bool)
	// Configure reads the bot's own settings from env, together with the shared
	// ones, so one error names every bad key before anything is opened.
	Configure func(env *config.Env) Setup
}

// Setup is what a bot is made of, once its settings are read.
type Setup struct {
	Modules []module.New
	// Prefix starts a command. Empty means "!".
	Prefix string
	// Commands are as in module.Host.
	Commands []string
	// Speech and TTS are the speech servers, nil where none is set.
	Speech module.Transcriber
	TTS    module.Synthesizer
}

// settings is everything the bot reads from the environment, beside what its
// Command fixes.
type settings struct {
	shared config.Shared
	// platforms are all the bot lists, and links the ones it runs on.
	platforms messaging.Platforms
	links     []link
	store     []sqlite.Option
	community bool
	ownLimits bool
	name      string
	site      bool
	http      config.HTTP
	setup     Setup
	startJobs func(context.Context, messaging.Transport, module.Built, *slog.Logger) (wait func())
	afterFunc func(time.Duration, func()) (stop func() bool)
	// lookup is the environment itself, for the settings of the modules.
	lookup func(key string) (string, bool)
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
		community: cmd.Community,
		ownLimits: cmd.OwnLimits,
		setup:     cmd.Configure(env),
		lookup:    env.Lookup,
		startJobs: cmd.StartJobs,
		afterFunc: cmd.AfterFunc,
	}

	if cfg.startJobs == nil {
		cfg.startJobs = startJobs
	}

	if cmd.HTTP || cmd.Site {
		cfg.http = env.HTTP(cmd.HTTP, cmd.Site)
	}

	cfg.name, cfg.site = cmd.Name, cmd.Site && cfg.http.Addr != ""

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
