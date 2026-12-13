package cli_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
)

// dora is a user of Discord.
const dora bot.Address = "80351110224678912@discord"

// on returns platform with client as its connection.
func on(platform cli.Platform, client bot.Transport) cli.Platform {
	platform.Configure = func(*config.Env) cli.OpenClient { return using(client) }

	return platform
}

// greeter is a bot on WhatsApp and Discord that greets whoever writes to it.
func greeter(phone, server bot.Transport) cli.Command {
	cmd := runCommand(runApp(func(ctx context.Context, msg bot.Message, chat *bot.Chat) error {
		return chat.Send(ctx, "hello "+string(msg.Sender))
	}), nil)
	cmd.Platforms = []cli.Platform{on(whatsapp.Platform(), phone), on(discord.Platform(), server)}

	return cmd
}

func TestOneBotAnswersOnEveryPlatformTheOperatorChose(t *testing.T) {
	t.Parallel()

	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()

	phone, server := fake.New(), fake.New()
	done := started(ctx, greeter(phone, server),
		runEnvironment(t, map[string]string{config.KeyPlatforms: "whatsapp, Discord"}), nil)

	for client, sender := range map[*fake.Client]bot.Address{phone: alice, server: dora} {
		err := client.WaitConnected(ctx)
		if err != nil {
			t.Fatal(err)
		}

		client.Deliver(bot.Message{Sender: sender})

		err = client.WaitForActivity(ctx, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
	}

	stop()

	err := stopped(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}

	for client, sender := range map[*fake.Client]bot.Address{phone: alice, server: dora} {
		sent := client.Sent()
		if len(sent) != 1 || sent[0].Text != "hello "+string(sender) {
			t.Errorf("sent %+v, want one greeting to %s", sent, sender)
		}
	}
}

func TestABotRunsOnItsFirstPlatformUnlessToldOtherwise(t *testing.T) {
	t.Parallel()

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	phone, server := fake.New(), fake.New()
	done := started(ctx, greeter(phone, server), runEnvironment(t, nil), nil)

	err := phone.WaitConnected(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if server.Connected() {
		t.Error("the bot connected to a platform nobody chose")
	}

	stop()

	err = stopped(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}
}

func TestRunRefusesAPlatformTheBotDoesNotHave(t *testing.T) {
	t.Parallel()

	err := stopped(t, started(t.Context(), greeter(fake.New(), fake.New()),
		runEnvironment(t, map[string]string{config.KeyPlatforms: "whatsapp,telegram"}), nil))
	if !errors.Is(err, config.ErrNotAChoice) || !strings.Contains(err.Error(), "telegram") {
		t.Errorf("Run() = %v, want telegram refused", err)
	}
}

// An owner's address says which platform it is on, so one list holds the
// owners of all of them.
func TestOwnersOfEveryPlatformAreRegistered(t *testing.T) {
	t.Parallel()

	ranks := make(map[string]string)
	cmd := greeter(fake.New(), fake.New())
	cmd.Ranks = []auth.Rank{{Name: "member", Level: 1, Commands: []string{"help"}}}
	cmd.Configure = func(*config.Env) cli.Build {
		return func(ctx context.Context, _ *sql.DB, service *auth.Service, _ *slog.Logger) (cli.Built, error) {
			users, err := service.ListUsers(ctx)
			for _, user := range users {
				ranks[user.ID] = user.Rank
			}

			return cli.Built{}, errors.Join(errRunBuild, err)
		}
	}

	err := stopped(t, started(t.Context(), cmd,
		runEnvironment(t, map[string]string{config.KeyOwners: string(alice) + "," + string(dora)}), nil))
	if !errors.Is(err, errRunBuild) {
		t.Fatalf("Run() = %v, want %v", err, errRunBuild)
	}

	if len(ranks) != 2 || ranks[string(alice)] != "owner" || ranks[string(dora)] != "owner" {
		t.Errorf("registered %v, want alice and dora as owners", ranks)
	}
}
