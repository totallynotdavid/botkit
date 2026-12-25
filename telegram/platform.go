package telegram

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/messaging"
)

// KeyToken is the environment key of the bot's token.
const KeyToken = "TELEGRAM_TOKEN"

const serviceName = "Telegram"

// ErrInvalidAddress is wrapped by the error for text that is not a Telegram
// address.
var ErrInvalidAddress = errors.New("invalid Telegram address")

// replUser is who types in the offline REPL of a Telegram bot.
const replUser messaging.Address = "1000001" + addressSuffix

// Platform connects a bot to Telegram as a bot user. Its groups are the groups
// the bot is in, and the topics of a group that has them.
func Platform() messaging.Platform {
	return messaging.Platform{
		Name:       serviceName,
		ParseUser:  parseUserAddress,
		ParseGroup: parseGroupAddress,
		Owns:       func(addr messaging.Address) bool { return strings.HasSuffix(string(addr), addressSuffix) },
		REPLUser:   replUser,
		Configure: func(setting func(key, def string) string) (messaging.OpenClient, error) {
			token := setting(KeyToken, "")

			return func(ctx context.Context, database *sql.DB, log *slog.Logger) (messaging.Transport, error) {
				return New(ctx, token, database, log)
			}, nil
		},
	}
}

// addressSuffix ends every Telegram address, so that a bot on several platforms
// knows whose address it holds.
const addressSuffix = "@telegram"

// place is where a message goes: a chat, and the topic in it when the group has
// topics.
type place struct {
	chat  int64
	topic int
}

func (p place) address() messaging.Address {
	id := strconv.FormatInt(p.chat, 10)
	if p.topic != 0 {
		id += ":" + strconv.Itoa(p.topic)
	}

	return messaging.Address(id + addressSuffix)
}

func address(id int64) messaging.Address { return place{chat: id}.address() }

func parsePlace(addr messaging.Address) (place, error) {
	invalid := fmt.Errorf("%w: %q", ErrInvalidAddress, addr)

	whole, ok := strings.CutSuffix(string(addr), addressSuffix)
	if !ok {
		return place{}, invalid
	}

	chat, topic, hasTopic := strings.Cut(whole, ":")

	number, err := strconv.ParseInt(chat, 10, 64)
	if err != nil || number == 0 {
		return place{}, invalid
	}

	parsed := place{chat: number}

	if hasTopic {
		parsed.topic, err = strconv.Atoi(topic)
		if err != nil || parsed.topic <= 0 || number > 0 {
			return place{}, invalid
		}
	}

	return parsed, nil
}

// parseID returns the ID of the user or group in addr.
func parseID(addr messaging.Address) (int64, error) {
	parsed, err := parsePlace(addr)

	return parsed.chat, err
}

// parseUserAddress takes only a whole address, such as "123456789@telegram". A
// user's bare ID looks like a phone number.
func parseUserAddress(raw string) (messaging.Address, error) {
	parsed, err := parsePlace(messaging.Address(strings.TrimSpace(raw)))
	if err != nil {
		return "", err
	}

	if parsed.chat < 0 {
		return "", fmt.Errorf("%w: %q is a group", ErrInvalidAddress, raw)
	}

	return parsed.address(), nil
}

// parseGroupAddress also takes a bare ID, such as "-1001234567890". No other
// service has negative ones.
func parseGroupAddress(raw string) (messaging.Address, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasSuffix(raw, addressSuffix) {
		raw += addressSuffix
	}

	parsed, err := parsePlace(messaging.Address(raw))
	if err != nil {
		return "", err
	}

	if parsed.chat > 0 {
		return "", fmt.Errorf("%w: %q is not a group, whose ID is negative", ErrInvalidAddress, raw)
	}

	return parsed.address(), nil
}
