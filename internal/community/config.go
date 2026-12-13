package community

import (
	"time"

	"github.com/totallynotdavid/botkit/internal/config"
)

// KeyPrefix is the environment key of the text that starts a command.
const KeyPrefix = "COMMUNITY_PREFIX"

const (
	defaultPrefix = "!"
	// requestsPerMinute lets a moderator set up a server in one sitting.
	requestsPerMinute = 20
)

// DefaultRateLimit is the limit for the commands of one member.
func DefaultRateLimit() config.RateLimit {
	return config.RateLimit{Requests: requestsPerMinute, Period: time.Minute, Cooldown: time.Minute}
}

// Config holds the settings an operator fixes for every community. What differs
// between communities is set from the chat and kept in Store.
type Config struct {
	Prefix string
}

// ConfigFromEnv reads the bot's settings.
func ConfigFromEnv(env *config.Env) Config {
	return Config{Prefix: env.String(KeyPrefix, defaultPrefix)}
}
