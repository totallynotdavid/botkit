package team

import (
	"time"

	"github.com/totallynotdavid/botkit/internal/config"
)

// KeyPrefix is the environment key of the text that starts a command.
const KeyPrefix = "TEAM_PREFIX"

const (
	defaultPrefix = "!"
	// requestsPerMinute lets a manager give out the work of a day in one sitting.
	requestsPerMinute = 20
)

// DefaultRateLimit is the limit for the commands of one member.
func DefaultRateLimit() config.RateLimit {
	return config.RateLimit{Requests: requestsPerMinute, Period: time.Minute, Cooldown: time.Minute}
}

// Config holds the settings an operator fixes for every team.
type Config struct {
	Prefix string
}

// ConfigFromEnv reads the bot's settings.
func ConfigFromEnv(env *config.Env) Config {
	return Config{Prefix: env.String(KeyPrefix, defaultPrefix)}
}
