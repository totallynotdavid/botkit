package discord

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/disgoorg/snowflake/v2"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
)

// KeyToken is the environment key of the bot's token.
const KeyToken = "DISCORD_TOKEN"

// ErrInvalidAddress is wrapped by the error for text that is not a Discord ID.
var ErrInvalidAddress = errors.New("invalid Discord ID")

// Platform connects a bot to Discord as a bot user. Its groups are the channels
// of servers it can manage.
func Platform() cli.Platform {
	return cli.Platform{
		Name:       "Discord",
		ParseUser:  parseAddress,
		ParseGroup: parseAddress,
		Community:  true,
		Configure: func(env *config.Env) cli.OpenClient {
			token := env.String(KeyToken, "")

			return func(_ context.Context, _ *sql.DB, log *slog.Logger) (bot.Transport, error) {
				return New(token, log), nil
			}
		},
	}
}

// parseAddress reads the ID that Discord's "Copy ID" gives for a user or a
// channel, such as "80351110224678912".
func parseAddress(raw string) (bot.Address, error) {
	id, err := parseID(bot.Address(strings.TrimSpace(raw)))
	if err != nil {
		return "", err
	}

	return address(id), nil
}

func parseID(raw bot.Address) (snowflake.ID, error) {
	id, err := snowflake.Parse(string(raw))
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidAddress, raw)
	}

	return id, nil
}

func address(id snowflake.ID) bot.Address { return bot.Address(id.String()) }
