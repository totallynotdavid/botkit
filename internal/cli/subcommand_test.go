package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// counting is a command with one subcommand, which reads the store.
func counting() cli.Command {
	cmd := idle()
	cmd.Subcommands = []messaging.Subcommand{{
		Name:  "count",
		Usage: "[--help]",
		Run: func(ctx context.Context, operator messaging.Operator, args []string) error {
			if len(args) > 0 {
				return messaging.ErrUsage
			}

			var one int

			err := operator.Database.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
			if err != nil {
				return err //nolint:wrapcheck // the test reads it as it is.
			}

			_, err = operator.Out.Write([]byte("counted\n"))

			return err //nolint:wrapcheck // the test reads it as it is.
		},
	}}

	return cmd
}

// operate runs the command line args against the store in the environment and
// returns the exit status and what the command wrote to its output.
func operate(t *testing.T, cmd cli.Command, args ...string) (status int, out string) {
	t.Helper()

	var written bytes.Buffer

	status = cli.Execute(t.Context(), cmd, args, &written)

	return status, written.String()
}

// useStore points the commands at a store the bot has created, as its first
// start does.
func useStore(t *testing.T) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "bot.db")

	database, err := sqlite.Open(t.Context(), path, sqlite.WithoutSync())
	if err != nil {
		t.Fatal(err)
	}

	err = database.Close()
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv(config.KeyStore, path)
}

// A command run from the wrong directory or without the bot's environment
// finds no store. It fails and creates nothing, so the operator is never told
// of a change to a database the bot does not read.
func TestSubcommandsFailWhenTheStoreDoesNotExist(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(config.KeyStore, filepath.Join(dir, "botkit.db"))

	out := run(t, counting(), cli.ExitFailure, "count")
	if out != "" {
		t.Errorf("count wrote %q, want no output", out)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) > 0 {
		t.Errorf("the command created %d files in the store's directory, want none", len(entries))
	}
}

func run(t *testing.T, cmd cli.Command, want int, args ...string) string {
	t.Helper()

	status, out := operate(t, cmd, args...)
	if status != want {
		t.Errorf("%s exited %d, want %d", strings.Join(args, " "), status, want)
	}

	return out
}

func TestBotSubcommandRunsAgainstTheOpenStore(t *testing.T) { //nolint:paralleltest // The store path comes from the environment.
	useStore(t)

	out := run(t, counting(), cli.ExitOK, "count")
	if out != "counted\n" {
		t.Errorf("count wrote %q, want %q", out, "counted\n")
	}

	run(t, counting(), cli.ExitUsage, "count", "surplus")
}
