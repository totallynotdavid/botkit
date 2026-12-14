package module

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/speech"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	defaultPrefix = "!"
	// requestsPerMinute lets a moderator set up a community in one sitting.
	requestsPerMinute = 20
)

// Bot describes a bot made of modules.
type Bot struct {
	// Name is the binary's name, which its messages start with.
	Name string
	// Platforms are the services the bot can run on, at least one. The operator
	// picks among them with BOTKIT_PLATFORMS; the first is the default.
	Platforms []messaging.Platform
	// Modules are its features. Help lists their commands in this order.
	Modules []New
	// HTTP lets other programs reach the modules' hooks, once the operator sets
	// BOTKIT_HTTP_ADDR.
	HTTP bool
}

// Command is the command line of the bot's binary.
func (b Bot) Command() cli.Command {
	return cli.Command{
		Name:      b.Name,
		Platforms: b.Platforms,
		Community: true,
		HTTP:      b.HTTP,
		RateLimit: config.RateLimit{Requests: requestsPerMinute, Period: time.Minute, Cooldown: time.Minute},
		Configure: b.configure,
	}
}

func (b Bot) configure(env *config.Env) cli.Build {
	prefix := env.String(config.KeyPrefix, defaultPrefix)
	transcriber := speech.New(env.Speech())
	synthesizer := speech.NewTTS(env.TTS())

	return func(ctx context.Context, database *sql.DB, users *auth.Service, log *slog.Logger) (cli.Built, error) {
		host := Host{
			Database: database, Log: log, Prefix: prefix, Speech: transcriber, TTS: synthesizer,
			Owns: func(ctx context.Context, user messaging.Address) (bool, error) {
				return users.IsOwner(ctx, string(user))
			},
		}

		built, err := Build(ctx, host, b.Modules...)
		if err != nil {
			return cli.Built{}, fmt.Errorf("set up the %s bot: %w", b.Name, err)
		}

		return built, nil
	}
}
