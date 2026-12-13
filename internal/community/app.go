// Package community is a bot that helps run a community: it greets members, lets
// them pick roles, records warnings, removes troublemakers and posts on a
// schedule. Each community configures it from the chat. Who may do what is the
// service's own permissions, so the bot keeps no list of moderators.
package community

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	_ "time/tzdata" // for a host without the timezone database.
	"unicode"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/command"
)

// App answers the commands and greets new members.
type App struct {
	*command.Router

	store  *store
	log    *slog.Logger
	prefix string
}

var (
	_ bot.App         = (*App)(nil)
	_ bot.Selective   = (*App)(nil)
	_ bot.JoinHandler = (*App)(nil)
)

// New creates an App that keeps its state in database.
func New(ctx context.Context, database *sql.DB, cfg Config, log *slog.Logger) (*App, error) {
	store, err := newStore(ctx, database)
	if err != nil {
		return nil, err
	}

	app := &App{store: store, log: log, prefix: cfg.Prefix}

	app.Router = command.NewRouter(cfg.Prefix, command.Everyone{}, app.commands()...)
	app.IgnoreUnknown = true

	return app, nil
}

func (a *App) commands() []command.Command {
	return []command.Command{
		a.rolesCommand(),
		a.joinCommand(),
		a.leaveCommand(),
		a.warningsCommand(),
		a.warnCommand(),
		a.unwarnCommand(),
		a.timeoutCommand(),
		a.kickCommand(),
		a.modlogCommand(),
		a.welcomeCommand(),
		a.autoroleCommand(),
		a.postCommand(),
		a.postsCommand(),
		a.unpostCommand(),
		a.timezoneCommand(),
	}
}

// request is one use of a command inside a community.
type request struct {
	msg    bot.Message
	args   string
	chat   *bot.Chat
	server bot.Community
}

// authorize refuses the request unless its author may do action to target.
func (r request) authorize(ctx context.Context, action bot.Action, target bot.Address) error {
	err := r.server.Authorize(ctx, r.msg.Community, r.msg.User, action, target)
	if err != nil {
		return fmt.Errorf("authorize: %w", err)
	}

	return nil
}

func (r request) member(ctx context.Context, ref string) (bot.Entity, error) {
	member, err := r.server.FindMember(ctx, r.msg.Community, ref)
	if err != nil {
		return bot.Entity{}, fmt.Errorf("find member: %w", err)
	}

	return member, nil
}

func (r request) role(ctx context.Context, ref string) (bot.Entity, error) {
	role, err := r.server.FindRole(ctx, r.msg.Community, ref)
	if err != nil {
		return bot.Entity{}, fmt.Errorf("find role: %w", err)
	}

	return role, nil
}

func (r request) channel(ctx context.Context, ref string) (bot.Entity, error) {
	channel, err := r.server.FindChannel(ctx, r.msg.Community, ref)
	if err != nil {
		return bot.Entity{}, fmt.Errorf("find channel: %w", err)
	}

	return channel, nil
}

func (r request) reply(ctx context.Context, format string, args ...any) error {
	err := r.chat.Send(ctx, fmt.Sprintf(format, args...))
	if err != nil {
		return fmt.Errorf("reply: %w", err)
	}

	return nil
}

// serverCommand is a command that only makes sense inside a community.
type serverCommand struct {
	name string
	info command.Info
	run  func(ctx context.Context, req request) error
}

func (c *serverCommand) Name() string { return c.name }

func (c *serverCommand) Info() command.Info { return c.info }

func (c *serverCommand) Run(ctx context.Context, msg bot.Message, args string, chat *bot.Chat) error {
	if msg.Community == "" {
		return bot.Refuse("That only works inside a server.")
	}

	server, err := chat.Community()
	if err != nil {
		return fmt.Errorf("reach the community: %w", err)
	}

	return c.run(ctx, request{msg: msg, args: args, chat: chat, server: server})
}

// command builds a serverCommand. usage and examples are written without the
// prefix.
func (a *App) command(name, description, usage string, examples []string, run func(context.Context, request) error) *serverCommand {
	info := command.Info{Description: description, Usage: a.prefix + usage}
	for _, example := range examples {
		info.Examples = append(info.Examples, a.prefix+example)
	}

	return &serverCommand{name: name, info: info, run: run}
}

// usage refuses a request that lacks an argument.
func (a *App) usage(name string) error {
	return bot.Refuse("Something is missing there. See `%shelp %s`.", a.prefix, name)
}

// cutWord splits text at its first run of white space.
func cutWord(text string) (word, rest string) {
	text = strings.TrimSpace(text)

	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		return text, ""
	}

	return text[:end], strings.TrimSpace(text[end:])
}

// isRefusal reports whether err is an answer for a user, such as a role that no
// longer exists, and not a failure.
func isRefusal(err error) bool {
	_, refused := errors.AsType[*bot.RefusalError](err)

	return refused
}
