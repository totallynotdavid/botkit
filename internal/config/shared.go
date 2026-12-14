package config

import (
	"log/slog"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// Environment keys every bot reads.
const (
	KeyPlatforms         = "BOTKIT_PLATFORMS"
	KeyStore             = "BOTKIT_STORE_PATH"
	KeyLogLevel          = "BOTKIT_LOG_LEVEL"
	KeyOwners            = "BOTKIT_OWNERS"
	KeyRateLimitRequests = "BOTKIT_RATE_LIMIT_REQUESTS"
	KeyRateLimitPeriod   = "BOTKIT_RATE_LIMIT_PERIOD"
	KeyRateLimitCooldown = "BOTKIT_RATE_LIMIT_COOLDOWN"
	KeyMaxInFlight       = "BOTKIT_MAX_IN_FLIGHT"
	KeyOwnMessages       = "BOTKIT_OWN_MESSAGES"
	KeyAllowOnly         = "BOTKIT_ALLOW_ONLY"
	KeyChats             = "BOTKIT_CHATS"
)

// KeyPrefix is the environment key of the text that starts a command, for a bot
// made of modules.
const KeyPrefix = "BOTKIT_PREFIX"

// RateLimit is how many requests each user gets per period, and how long the
// bot waits before telling a user over the limit again.
type RateLimit struct {
	Requests int
	Period   time.Duration
	Cooldown time.Duration
}

// Shared is the configuration every bot has.
type Shared struct {
	// Store is the path of the SQLite file holding the bot's session and data.
	Store       string
	LogLevel    slog.Level
	Owners      []bot.Address
	RateLimit   RateLimit
	MaxInFlight int
	// OwnMessages makes the bot answer messages sent from its own account.
	OwnMessages bool
	// AllowOnly limits the senders the bot answers to these users. Empty means
	// everyone.
	AllowOnly []bot.Address
	// Chats limits the bot to these chats and communities. Empty means everywhere.
	Chats []bot.Address
}

// ParseAddress reads an address the operator typed.
type ParseAddress func(raw string) (bot.Address, error)

const (
	defaultRequests = 5
	defaultCooldown = 5 * time.Minute
)

// DefaultShared returns the settings of a bot that sets nothing.
func DefaultShared() Shared {
	return Shared{
		Store:    "botkit.db",
		LogLevel: slog.LevelInfo,
		RateLimit: RateLimit{
			Requests: defaultRequests,
			Period:   time.Minute,
			Cooldown: defaultCooldown,
		},
		MaxInFlight: bot.DefaultMaxInFlight,
	}
}

// Shared reads the shared settings, each falling back to its value in def.
// parseUser and parseChat check each address in a list here, so a malformed one
// fails startup with the key named.
func (e *Env) Shared(def Shared, parseUser, parseChat ParseAddress) Shared {
	return Shared{
		Store:     e.String(KeyStore, def.Store),
		LogLevel:  e.Level(KeyLogLevel, def.LogLevel),
		Owners:    e.addresses(KeyOwners, def.Owners, parseUser),
		AllowOnly: e.addresses(KeyAllowOnly, def.AllowOnly, parseUser),
		Chats:     e.addresses(KeyChats, def.Chats, parseChat),
		RateLimit: RateLimit{
			Requests: e.Int(KeyRateLimitRequests, def.RateLimit.Requests, 1),
			Period:   e.Duration(KeyRateLimitPeriod, def.RateLimit.Period, time.Millisecond),
			Cooldown: e.Duration(KeyRateLimitCooldown, def.RateLimit.Cooldown, 0),
		},
		MaxInFlight: e.Int(KeyMaxInFlight, def.MaxInFlight, 1),
		OwnMessages: e.Bool(KeyOwnMessages, def.OwnMessages),
	}
}

// addresses reads the comma-separated addresses at key, skipping blank entries.
// It returns def when the key is unset or an entry is malformed.
func (e *Env) addresses(key string, def []bot.Address, parse ParseAddress) []bot.Address {
	names := make([]string, len(def))
	for i, address := range def {
		names[i] = string(address)
	}

	e.record(key, strings.Join(names, ","))

	raw, set := e.value(key)
	if !set {
		return def
	}

	var addresses []bot.Address

	for entry := range strings.SplitSeq(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		address, err := parse(entry)
		if err != nil {
			e.fail(key, raw, err)

			return def
		}

		addresses = append(addresses, address)
	}

	return addresses
}
