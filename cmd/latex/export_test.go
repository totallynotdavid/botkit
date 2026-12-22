package main

import (
	"context"
	"log/slog"

	"github.com/risinghq/botkit/internal/cli"
	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/sqlite"
	"github.com/risinghq/botkit/messaging"
)

// Run is the run subcommand with the environment and the WhatsApp connection
// the caller supplies, over a store that does not wait for the disk.
func Run(ctx context.Context, env *config.Env, log *slog.Logger, open messaging.OpenClient) error {
	cmd := botCommand()
	cmd.Store = []sqlite.Option{sqlite.WithoutSync()}

	return cli.Run(ctx, cmd, env, log, open) //nolint:wrapcheck // the tests read Run's error as it is.
}
