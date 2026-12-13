package main_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	communitycmd "github.com/totallynotdavid/botkit/cmd/community"
	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/community"
	"github.com/totallynotdavid/botkit/internal/config"
)

func environment(t *testing.T, vars map[string]string) *config.Env {
	t.Helper()

	vars[config.KeyStore] = filepath.Join(t.TempDir(), "bot.db")

	return config.New(func(key string) (string, bool) {
		raw, ok := vars[key]

		return raw, ok
	})
}

func TestTheBotIsSetUpFromChatWithTheConfiguredPrefix(t *testing.T) {
	t.Parallel()

	server := fake.NewServer()
	env := environment(t, map[string]string{community.KeyPrefix: "?"})
	open := func(context.Context, *sql.DB, *slog.Logger) (bot.Transport, error) { return server, nil }
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)

	go func() { stopped <- cli.Run(ctx, communitycmd.Command(), env, slog.New(slog.DiscardHandler), open) }()

	err := server.WaitConnected(ctx)
	if err != nil {
		t.Fatal(err)
	}

	server.Post(fake.Owner, fake.General, "!welcome set Wrong prefix")
	server.Post(fake.Owner, fake.General, "?welcome set Hi {user}!")

	err = server.WaitForWork(ctx)
	if err != nil {
		t.Fatal(err)
	}

	server.Join("rosa")

	err = server.WaitForWork(ctx)
	if err != nil {
		t.Fatal(err)
	}

	stop()

	err = <-stopped
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() error = %v, want %v", err, context.Canceled)
	}

	sent := server.Sent()
	if len(sent) == 0 || sent[len(sent)-1].Text != "Hi @rosa!" {
		t.Errorf("sent %+v, want rosa greeted last", sent)
	}
}

func TestWithoutATokenTheOperatorIsToldWhatToSet(t *testing.T) {
	t.Parallel()

	cmd := communitycmd.Command()
	env := environment(t, map[string]string{})

	err := cli.Run(t.Context(), cmd, env, slog.New(slog.DiscardHandler), cmd.Platform.Configure(env))

	ended, ok := errors.AsType[*bot.SessionEndedError](err)
	if !ok || ended.Reason != bot.NotPaired || !strings.Contains(ended.Remedy, "DISCORD_TOKEN") {
		t.Errorf("Run() error = %v, want the session to end asking for DISCORD_TOKEN", err)
	}
}
