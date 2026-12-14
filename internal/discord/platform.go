package discord

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/disgoorg/snowflake/v2"

	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
)

// KeyToken is the environment key of the bot's token.
const KeyToken = "DISCORD_TOKEN"

// ErrInvalidAddress is wrapped by the error for text that is not a Discord ID.
var ErrInvalidAddress = errors.New("invalid Discord ID")

// replUser is who types in the offline REPL of a Discord bot.
const replUser messaging.Address = "100000000000000001" + addressSuffix

// Platform connects a bot to Discord as a bot user. Its groups are the channels
// of the servers the bot is in.
func Platform() cli.Platform {
	return cli.Platform{
		Name:       "Discord",
		ParseUser:  parseAddress,
		ParseGroup: parseAddress,
		Owns:       func(addr messaging.Address) bool { return strings.HasSuffix(string(addr), addressSuffix) },
		REPLUser:   replUser,
		Configure: func(env *config.Env) cli.OpenClient {
			token := env.String(KeyToken, "")

			return func(_ context.Context, _ *sql.DB, log *slog.Logger) (messaging.Transport, error) {
				return New(token, log), nil
			}
		},
	}
}

// addressSuffix ends every Discord address, so that a bot on several platforms
// knows whose address it holds.
const addressSuffix = "@discord"

// minBareID is the fewest digits an ID without its server may have. A phone
// number has at most 15, and Discord's own IDs have 17 or more.
const minBareID = 16

// parseAddress reads the ID that Discord's "Copy ID" gives for a user or a
// channel, such as "80351110224678912", or a whole address.
func parseAddress(raw string) (messaging.Address, error) {
	raw = strings.TrimSpace(raw)

	digits, whole := strings.CutSuffix(raw, addressSuffix)
	if !whole && len(digits) < minBareID {
		return "", fmt.Errorf("%w: %q", ErrInvalidAddress, raw)
	}

	id, err := parseSnowflake(digits)
	if err != nil {
		return "", err
	}

	return address(id), nil
}

// parseID returns the Discord ID in addr, which must be a Discord address.
func parseID(addr messaging.Address) (snowflake.ID, error) {
	digits, ok := strings.CutSuffix(string(addr), addressSuffix)
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrInvalidAddress, addr)
	}

	return parseSnowflake(digits)
}

func parseSnowflake(digits string) (snowflake.ID, error) {
	id, err := snowflake.Parse(digits)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidAddress, digits)
	}

	return id, nil
}

func address(id snowflake.ID) messaging.Address {
	return messaging.Address(id.String() + addressSuffix)
}
