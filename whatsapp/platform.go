package whatsapp

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/risinghq/botkit/messaging"
)

const serviceName = "WhatsApp"

// replUser is who types in the offline REPL of a WhatsApp bot.
const replUser messaging.Address = "51900000001@s.whatsapp.net"

// Platform connects a bot to WhatsApp as a linked device, and adds the pair
// subcommand that links it.
func Platform() messaging.Platform {
	return messaging.Platform{
		Name:        serviceName,
		ParseUser:   ParseUser,
		ParseGroup:  ParseGroup,
		Owns:        owns,
		REPLUser:    replUser,
		Configure:   configure,
		Subcommands: []messaging.Subcommand{pairSubcommand()},
	}
}

func configure(setting func(key, def string) string) (messaging.OpenClient, error) {
	channels, err := parseChannels(setting(KeyChannels, ""))
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, database *sql.DB, log *slog.Logger) (messaging.Transport, error) {
		client, err := Open(ctx, database, log)
		if err != nil {
			return nil, err
		}

		client.channels = channels

		return client, nil
	}, nil
}

// parseChannels reads the invite codes of a comma-separated list of channel
// links.
func parseChannels(raw string) ([]string, error) {
	var channels []string

	for entry := range strings.SplitSeq(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		channel, err := parseChannel(entry)
		if err != nil {
			return nil, fmt.Errorf("%s=%q: %w", KeyChannels, raw, err)
		}

		channels = append(channels, channel)
	}

	return channels, nil
}

func pairSubcommand() messaging.Subcommand {
	return messaging.Subcommand{
		Name:  "pair",
		Usage: "[--phone +<digits>]",
		Check: func(args []string) error {
			_, err := pairPhone(args)

			return err
		},
		CreatesStore: true,
		Run: func(ctx context.Context, operator messaging.Operator, args []string) error {
			phone, err := pairPhone(args)
			if err != nil {
				return err
			}

			return Pair(ctx, operator.Database, operator.Log, PairOptions{Phone: phone, In: os.Stdin, Out: os.Stdout})
		},
	}
}

// pairPhone reads the arguments of pair. The phone is blank for a QR code.
func pairPhone(args []string) (string, error) {
	flags := flag.NewFlagSet("pair", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	phone := flags.String("phone", "", "link with a pairing code for this number, +<digits>, instead of a QR code")

	err := flags.Parse(args)
	if err != nil {
		return "", fmt.Errorf("%w: %w", messaging.ErrUsage, err)
	}

	if flags.NArg() > 0 {
		return "", fmt.Errorf("%w: unexpected argument %q", messaging.ErrUsage, flags.Arg(0))
	}

	if *phone != "" && !phonePattern.MatchString(*phone) {
		return "", fmt.Errorf("%w: %w: %q", messaging.ErrUsage, ErrInvalidPhone, *phone)
	}

	return *phone, nil
}
