package cli

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/speech"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

const (
	defaultPrefix = "!"
	// requestsPerMinute lets a moderator set up a community in one sitting.
	requestsPerMinute = 20
)

// ModuleBot is the command line of a bot made of modules. It has the fields of
// botkit.Bot, which converts to it.
type ModuleBot struct {
	Name      string
	Platforms []messaging.Platform
	Modules   []module.New
	HTTP      bool
}

// Command is the command line of the bot's binary.
func (b ModuleBot) Command() Command {
	return Command{
		Name:      b.Name,
		Platforms: b.Platforms,
		Community: true,
		HTTP:      b.HTTP,
		RateLimit: config.RateLimit{Requests: requestsPerMinute, Period: time.Minute, Cooldown: time.Minute},
		Configure: b.configure,
	}
}

func (b ModuleBot) configure(env *config.Env) Build {
	prefix := env.String(config.KeyPrefix, defaultPrefix)
	transcriber := speech.New(env.Speech())
	synthesizer := speech.NewTTS(env.TTS())

	return func(ctx context.Context, database *sql.DB, users *auth.Service, log *slog.Logger) (Built, error) {
		host := module.Host{
			Database: database, Log: log, Prefix: prefix,
			Owns: func(ctx context.Context, user messaging.Address) (bool, error) {
				return users.IsOwner(ctx, string(user))
			},
		}

		// A nil client in the interface would read as a server that is set.
		if transcriber != nil {
			host.Speech = transcriber
		}

		if synthesizer != nil {
			host.TTS = synthesizer
		}

		built, err := module.Build(ctx, host, b.Modules...)
		if err != nil {
			return Built{}, fmt.Errorf("set up the %s bot: %w", b.Name, err)
		}

		return Built{App: built.App, Jobs: built.Jobs, Hooks: built.Hooks, Close: built.Close}, nil
	}
}
