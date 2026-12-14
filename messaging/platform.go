package messaging

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"
)

// Platform is a messaging service a bot can run on. The package that connects
// to a service supplies its Platform, so a binary links only the services it
// lists.
type Platform struct {
	// Name is the service's name, for messages to the operator. In lower case it
	// is what the operator writes in BOTKIT_PLATFORMS.
	Name string
	// ParseUser and ParseGroup read an address the operator typed. They refuse
	// text that could never match one the service delivers.
	ParseUser, ParseGroup func(raw string) (Address, error)
	// Owns reports whether the service made addr, so that a bot on several
	// platforms sends through the right one. It knows every address the service
	// hands out, also those an operator cannot type.
	Owns func(addr Address) bool
	// REPLUser is who types in the offline REPL of a bot that manages no
	// community.
	REPLUser Address
	// Configure reads the service's own settings and returns the function that
	// connects to it. setting returns the value of an environment key, or def
	// when it is not set. An error names the key with the bad value. Configure
	// runs for every platform a bot lists, even one the operator left out, so it
	// does not require a setting that only the connection needs, such as a token.
	Configure func(setting func(key, def string) string) (OpenClient, error)
	// Subcommands are the service's own tasks for the operator, such as linking
	// an account.
	Subcommands []Subcommand
}

// OpenClient returns the connection to the service. It may keep its session in
// database.
type OpenClient func(ctx context.Context, database *sql.DB, log *slog.Logger) (Transport, error)

// Platforms are the services a bot lists.
type Platforms []Platform

// ParseUser reads a user's address on any of the platforms.
func (p Platforms) ParseUser(raw string) (Address, error) {
	return p.parse(func(platform Platform) (Address, error) { return platform.ParseUser(raw) })
}

// ParseGroup reads a group's address on any of the platforms.
func (p Platforms) ParseGroup(raw string) (Address, error) {
	return p.parse(func(platform Platform) (Address, error) { return platform.ParseGroup(raw) })
}

// ParseChat reads the address of a group, or of the user a direct chat is with,
// on any of the platforms.
func (p Platforms) ParseChat(raw string) (Address, error) {
	group, groupErr := p.ParseGroup(raw)
	if groupErr == nil {
		return group, nil
	}

	user, userErr := p.ParseUser(raw)
	if userErr == nil {
		return user, nil
	}

	return "", fmt.Errorf("%w; %w", groupErr, userErr)
}

// parse returns the address the first platform to accept it reads. When all
// refuse, the error holds the reason of each.
func (p Platforms) parse(with func(Platform) (Address, error)) (Address, error) {
	var refused error

	for _, platform := range p {
		addr, err := with(platform)

		switch {
		case err == nil:
			return addr, nil
		case refused == nil:
			refused = err
		default:
			refused = fmt.Errorf("%w; %w", refused, err)
		}
	}

	return "", refused
}

// ErrUsage is wrapped by the error of a subcommand run with arguments it does
// not accept. The command line answers it with the usage and exit status 2.
var ErrUsage = errors.New("usage")

// Subcommand is a task for the operator that a bot or its platform adds to the
// command line, beside run. It works on the bot's database while the bot runs
// or stops.
type Subcommand struct {
	// Name is the word after the binary's name.
	Name string
	// Usage is what follows Name in the usage message, for example
	// "list | clear <user>".
	Usage string
	// Check refuses arguments before the store is opened, so a mistyped
	// subcommand that creates the store leaves no file behind. Nil when Run
	// checks them.
	Check func(args []string) error
	// CreatesStore lets the subcommand run before the bot ever has. Without it
	// a missing store is an error.
	CreatesStore bool
	// Run does the task. It writes its result to op.Out and wraps ErrUsage in
	// the error for arguments it does not accept.
	Run func(ctx context.Context, op Operator, args []string) error
}

// Operator is what a subcommand works with: the bot's open database, the log,
// where the result goes, and the platforms the bot lists.
type Operator struct {
	Database  *sql.DB
	Log       *slog.Logger
	Out       io.Writer
	Platforms Platforms
}

// ParseUser reads a user's address as any of the bot's platforms writes it. Its
// error wraps ErrUsage.
func (o Operator) ParseUser(raw string) (Address, error) {
	return operand(raw, o.Platforms.ParseUser)
}

// ParseGroup reads a group's address as any of the bot's platforms writes it.
// Its error wraps ErrUsage.
func (o Operator) ParseGroup(raw string) (Address, error) {
	return operand(raw, o.Platforms.ParseGroup)
}

func operand(raw string, parse func(string) (Address, error)) (Address, error) {
	address, err := parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUsage, err)
	}

	return address, nil
}

const tablePadding = 2

// Table writes rows to Out as aligned columns.
func (o Operator) Table(rows ...[]string) error {
	table := tabwriter.NewWriter(o.Out, 0, 0, tablePadding, ' ', 0)

	for _, row := range rows {
		_, err := fmt.Fprintln(table, strings.Join(row, "\t"))
		if err != nil {
			return fmt.Errorf("write table: %w", err)
		}
	}

	err := table.Flush()
	if err != nil {
		return fmt.Errorf("write table: %w", err)
	}

	return nil
}
