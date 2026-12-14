package whatsapp

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
)

// replUser is who types in the offline REPL of a WhatsApp bot.
const replUser messaging.Address = "51900000001@s.whatsapp.net"

// Platform connects a bot to WhatsApp as a linked device, and adds the pair
// subcommand that links it.
func Platform() cli.Platform {
	return cli.Platform{
		Name:        "WhatsApp",
		ParseUser:   ParseUser,
		ParseGroup:  ParseGroup,
		Owns:        owns,
		REPLUser:    replUser,
		Configure:   configure,
		Subcommands: []cli.Subcommand{pairSubcommand()},
	}
}

func configure(env *config.Env) cli.OpenClient {
	channels := config.List(env, KeyChannels, nil, parseChannel)

	return func(ctx context.Context, database *sql.DB, log *slog.Logger) (messaging.Transport, error) {
		client, err := Open(ctx, database, log)
		if err != nil {
			return nil, err
		}

		client.channels = channels

		return client, nil
	}
}

func pairSubcommand() cli.Subcommand {
	return cli.Subcommand{
		Name:  "pair",
		Usage: "[--phone +<digits>]",
		Check: func(args []string) error {
			_, err := pairPhone(args)

			return err
		},
		CreatesStore: true,
		Run: func(ctx context.Context, operator cli.Operator, args []string) error {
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
		return "", fmt.Errorf("%w: %w", cli.ErrUsage, err)
	}

	if flags.NArg() > 0 {
		return "", fmt.Errorf("%w: unexpected argument %q", cli.ErrUsage, flags.Arg(0))
	}

	if *phone != "" && !phonePattern.MatchString(*phone) {
		return "", fmt.Errorf("%w: %w: %q", cli.ErrUsage, ErrInvalidPhone, *phone)
	}

	return *phone, nil
}
