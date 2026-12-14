package latex_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/latex"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

const aliceNumber messaging.Address = "51900000001@s.whatsapp.net"

func newDatabase(t *testing.T) *sql.DB {
	t.Helper()

	database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "latex.db"), sqlite.WithoutSync())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		err := database.Close()
		if err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	return database
}

func newHost(database *sql.DB) module.Host {
	return module.Host{Database: database, Log: slog.New(slog.DiscardHandler), Prefix: "!"}
}

// startBot runs the latex module over a fake client that reads groups.
func startBot(t *testing.T, database *sql.DB) (client *fake.Client, stop func()) {
	t.Helper()

	built, err := module.Build(t.Context(), newHost(database), latex.Module(latex.DefaultConfig()))
	if err != nil {
		t.Fatal(err)
	}

	client = fake.New()
	runtime := bot.New(client, built.App, slog.New(slog.DiscardHandler), bot.Options{Groups: true})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- runtime.Run(ctx) }()

	err = client.WaitConnected(ctx)
	if err != nil {
		t.Fatal(err)
	}

	return client, func() {
		cancel()

		err := <-done
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run() = %v, want context.Canceled", err)
		}

		err = built.Close()
		if err != nil {
			t.Errorf("close module: %v", err)
		}
	}
}

// say delivers a message from Alice, in a group when group is set, and waits
// for the bot to finish with it.
func say(t *testing.T, client *fake.Client, group bool, text string) {
	t.Helper()

	msg := messaging.Message{Sender: "lid:alice", User: aliceNumber, Text: text}
	if group {
		msg.Chat, msg.Community, msg.Group = "1@g.us", "1@g.us", true
	}

	client.Deliver(msg)

	err := client.WaitForWork(t.Context())
	if err != nil {
		t.Fatal(err)
	}
}

func TestModuleGreetsInDirectChats(t *testing.T) {
	t.Parallel()

	database := newDatabase(t)
	client, stop := startBot(t, database)
	say(t, client, false, "hola")

	sent := client.Sent()
	if len(sent) != 1 || !strings.Contains(sent[0].Text, "Tinta") {
		t.Fatalf("sent = %+v, want the welcome", sent)
	}

	if reactions := client.Reactions(); len(reactions) != 1 || reactions[0].Emoji != "👋" {
		t.Fatalf("reactions = %+v, want one welcome reaction", reactions)
	}

	stop()

	// The first visit is in the database, so a restart remembers it.
	client, stop = startBot(t, database)
	defer stop()

	say(t, client, false, "hello")

	const welcomeBack = "Welcome back! ✨ Use `!latex <equation>` to render math, or `!help` to see the menu."

	if sent := client.Sent(); len(sent) != 1 || sent[0].Text != welcomeBack {
		t.Fatalf("sent = %+v, want %q", sent, welcomeBack)
	}
}

func TestModuleGreetsAGroupOnlyWhenAsked(t *testing.T) {
	t.Parallel()

	client, stop := startBot(t, newDatabase(t))
	defer stop()

	say(t, client, true, "hola")

	if sent := client.Sent(); len(sent) != 0 {
		t.Fatalf("sent = %+v, want silence: people greet each other in groups", sent)
	}

	say(t, client, true, "!start")

	if sent := client.Sent(); len(sent) != 1 || !strings.Contains(sent[0].Text, "Tinta") {
		t.Fatalf("sent = %+v, want the welcome", sent)
	}
}
