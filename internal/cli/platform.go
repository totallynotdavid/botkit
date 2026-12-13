package cli

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/config"
)

// Platform is the messaging service a bot runs on. The package that connects to
// a service supplies its Platform, so a binary links only the services it uses.
type Platform struct {
	// Name is the service's name, for messages to the operator.
	Name string
	// ParseUser and ParseGroup read an address the operator typed. They refuse
	// text that could never match one the service delivers.
	ParseUser, ParseGroup func(raw string) (bot.Address, error)
	// Community is set when the service's groups are communities the bot manages
	// and its connection implements bot.Community. The bot then always reads
	// group messages, and the offline REPL plays in a made-up community.
	Community bool
	// REPLUser is who types in the offline REPL of a service without
	// communities.
	REPLUser bot.Address
	// Configure reads the service's own settings from env and returns the
	// function that connects to it. A setting only the connection needs, such as
	// a token, is not required here, so the REPL and the operator's subcommands
	// work without it.
	Configure func(env *config.Env) OpenClient
	// Subcommands are the service's own tasks for the operator, such as linking
	// an account.
	Subcommands []Subcommand
}

// OpenClient returns the connection to the service. It may keep its session in
// database.
type OpenClient func(ctx context.Context, database *sql.DB, log *slog.Logger) (bot.Transport, error)
