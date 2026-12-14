// Package module is what a feature of a bot is written with. A module is one
// feature: its commands, what it does when a member joins, its jobs, the HTTP
// requests it answers and its tables. A bot is a list of modules, which
// botkit.Main runs.
//
//	func hello(context.Context, module.Host) (module.Module, error) {
//		return module.Module{Commands: []module.Command{{
//			Name:        "hello",
//			Description: "Say hello.",
//			Usage:       "hello",
//			Place:       module.InBoth,
//			Run: func(ctx context.Context, req module.Request) error {
//				return req.Reply(ctx, "Hello!")
//			},
//		}}}, nil
//	}
package module

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/totallynotdavid/botkit/internal/command"
	"github.com/totallynotdavid/botkit/messaging"
)

// Host is what a bot gives its modules. A module creates its own tables in
// Database, which the other modules share, and reads no other module's.
type Host struct {
	Database *sql.DB
	Log      *slog.Logger
	// Prefix starts a command.
	Prefix string
	// Speech turns audio into text. It is nil while the operator sets no server
	// for it.
	Speech Transcriber
	// TTS turns text into audio. It is nil while the operator sets no server
	// for it.
	TTS Synthesizer
	// Owns reports whether user is one of the people who run the bot, whom the
	// operator names in BOTKIT_OWNERS. It is nil in a bot that has none.
	Owns func(ctx context.Context, user messaging.Address) (bool, error)
}

// Transcriber writes down what is said in audio of the given MIME type.
type Transcriber interface {
	Transcribe(ctx context.Context, audio []byte, mimeType string) (string, error)
}

// Synthesizer speaks text, as audio.
type Synthesizer interface {
	Synthesize(ctx context.Context, text string) ([]byte, error)
}

// IsOwner reports whether user is one of the people who run the bot.
func (h Host) IsOwner(ctx context.Context, user messaging.Address) (bool, error) {
	if h.Owns == nil {
		return false, nil
	}

	return h.Owns(ctx, user)
}

// Module is one feature of a bot. Every field is optional.
type Module struct {
	Commands []Command
	// OnJoin runs when a member joins a community. The other modules' run even
	// when it fails.
	OnJoin func(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error
	// OnMove moves what the module keeps about a community in its own tables, as
	// part of change. Settings move on their own.
	OnMove func(ctx context.Context, change *sql.Tx, move Move) error
	// OnDelete drops what the module keeps in its own tables about a place that
	// no longer exists, as part of change. Settings that name it are dropped on
	// their own.
	OnDelete func(ctx context.Context, change *sql.Tx, place messaging.Address) error
	Jobs     []Job
	Hooks    []Hook
}

// New sets a module up.
type New func(ctx context.Context, host Host) (Module, error)

// Built is what a list of modules comes to: what answers messages, and the work
// beside it.
type Built struct {
	App   messaging.App
	Jobs  []Job
	Hooks []Hook
}

// Build makes a bot of parts. Help lists the commands in the order of parts. Two
// parts with a command of the same name are a programming error, and Build
// panics.
func Build(ctx context.Context, host Host, parts ...New) (Built, error) {
	var (
		commands []command.Command
		joined   app
		jobs     []Job
		hooks    []Hook
	)

	places, err := openPlaces(ctx, host.Database)
	if err != nil {
		return Built{}, err
	}

	joined.places = places

	for _, part := range parts {
		built, err := part(ctx, host)
		if err != nil {
			return Built{}, err
		}

		for i := range built.Commands {
			commands = append(commands, &routed{
				Command: built.Commands[i], prefix: host.Prefix, isOwner: host.IsOwner, forget: places.forget,
			})
		}

		if built.OnJoin != nil {
			joined.onJoin = append(joined.onJoin, built.OnJoin)
		}

		if built.OnMove != nil {
			places.onMove = append(places.onMove, built.OnMove)
		}

		if built.OnDelete != nil {
			places.onDelete = append(places.onDelete, built.OnDelete)
		}

		jobs = append(jobs, built.Jobs...)
		hooks = append(hooks, built.Hooks...)
	}

	// Each command checks the service's own permissions.
	joined.Router = command.NewRouter(host.Prefix, command.Everyone{}, commands...)
	joined.IgnoreUnknown = true

	return Built{App: &joined, Jobs: jobs, Hooks: hooks}, nil
}

// app is the messaging.App of a list of modules.
type app struct {
	*command.Router

	places *places
	onJoin []func(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error
}

var (
	_ messaging.App         = (*app)(nil)
	_ messaging.Selective   = (*app)(nil)
	_ messaging.JoinHandler = (*app)(nil)
)

// Handle implements messaging.App.
func (a *app) Handle(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	if msg.Group {
		err := a.places.settle(ctx, msg.Chat, msg.Community)
		if err != nil {
			return err
		}
	}

	return a.Router.Handle(ctx, msg, chat) //nolint:wrapcheck // app is the Router with more.
}

// HandleJoin implements messaging.JoinHandler.
func (a *app) HandleJoin(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error {
	err := a.places.settle(ctx, join.Lobby, join.Community)
	if err != nil {
		return err
	}

	failures := make([]error, 0, len(a.onJoin))
	for _, handle := range a.onJoin {
		failures = append(failures, handle(ctx, join, chat))
	}

	return errors.Join(failures...)
}
