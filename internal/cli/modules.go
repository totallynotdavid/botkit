package cli

import (
	"cmp"
	"time"

	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/speech"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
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
	Prefix    string
	Commands  []string
	OwnLimits bool
	HTTP      bool
	Site      bool
}

// Command is the command line of the bot's binary.
func (b ModuleBot) Command() Command {
	return Command{
		Name:      b.Name,
		Platforms: b.Platforms,
		Community: true,
		OwnLimits: b.OwnLimits,
		HTTP:      b.HTTP,
		Site:      b.Site,
		RateLimit: config.RateLimit{Requests: requestsPerMinute, Period: time.Minute, Cooldown: time.Minute},
		Configure: b.configure,
	}
}

func (b ModuleBot) configure(env *config.Env) Setup {
	setup := Setup{
		Modules:  b.Modules,
		Prefix:   env.String(config.KeyPrefix, cmp.Or(b.Prefix, defaultPrefix)),
		Commands: b.Commands,
	}

	// A nil client in the interface would read as a server that is set.
	transcriber := speech.New(env.Speech())
	if transcriber != nil {
		setup.Speech = transcriber
	}

	synthesizer := speech.NewTTS(env.TTS())
	if synthesizer != nil {
		setup.TTS = synthesizer
	}

	return setup
}
