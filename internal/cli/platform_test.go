package cli_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
	"github.com/totallynotdavid/botkit/messaging"
)

// dora is a user of Discord.
const dora messaging.Address = "80351110224678912@discord"

// on returns platform with client as its connection.
func on(platform messaging.Platform, client messaging.Transport) messaging.Platform {
	platform.Configure = func(func(string, string) string) (messaging.OpenClient, error) { return using(client), nil }

	return platform
}

// greeter is a bot on WhatsApp and Discord that greets whoever writes to it.
func greeter(phone, server messaging.Transport) cli.Command {
	cmd := runCommand(runApp(func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
		return chat.Send(ctx, "hello "+string(msg.Sender))
	}))
	cmd.Platforms = []messaging.Platform{on(whatsapp.Platform(), phone), on(discord.Platform(), server)}

	return cmd
}

func TestOneBotAnswersOnEveryPlatformTheOperatorChose(t *testing.T) {
	t.Parallel()

	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()

	phone, server := fake.New(), fake.New()
	done := started(ctx, greeter(phone, server),
		runEnvironment(t, map[string]string{config.KeyPlatforms: "whatsapp, Discord"}), nil)

	for client, sender := range map[*fake.Client]messaging.Address{phone: alice, server: dora} {
		err := client.WaitConnected(ctx)
		if err != nil {
			t.Fatal(err)
		}

		client.Deliver(messaging.Message{Sender: sender})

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

	for client, sender := range map[*fake.Client]messaging.Address{phone: alice, server: dora} {
		sent := client.Sent()
		if len(sent) != 1 || sent[0].Text != "hello "+string(sender) {
			t.Errorf("sent %+v, want one greeting to %s", sent, sender)
		}
	}
}

func TestEveryAddressBelongsToTheServiceThatMadeIt(t *testing.T) {
	t.Parallel()

	phone, server := whatsapp.Platform(), discord.Platform()

	for addr, onPhone := range map[messaging.Address]bool{
		alice:                           true,
		group:                           true,
		"200000000000001@lid":           true,
		"120363000000000099@newsletter": true,
		dora:                            false,
	} {
		if phone.Owns(addr) != onPhone || server.Owns(addr) == onPhone {
			t.Errorf("%s: WhatsApp owns it: %t, Discord owns it: %t, want WhatsApp: %t",
				addr, phone.Owns(addr), server.Owns(addr), onPhone)
		}
	}
}

func TestABotWorksOnlyInTheChatsTheOperatorLists(t *testing.T) {
	t.Parallel()

	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()

	const server messaging.Address = "81384788765712384@discord"

	phone, guild := fake.New(), fake.New()
	cmd := greeter(phone, guild)
	cmd.Groups = true
	done := started(ctx, cmd, runEnvironment(t, map[string]string{
		config.KeyPlatforms: "whatsapp, discord",
		config.KeyChats:     string(group) + ", 81384788765712384, " + string(alice),
	}), nil)

	for _, client := range []*fake.Client{phone, guild} {
		err := client.WaitConnected(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}

	phone.Deliver(messaging.Message{Sender: bob})
	phone.Deliver(messaging.Message{Sender: alice})
	phone.Deliver(messaging.Message{Sender: bob, Chat: group, Community: group, Group: true})
	guild.Deliver(messaging.Message{Sender: dora})
	guild.Deliver(messaging.Message{Sender: dora, Chat: "1@discord", Community: server, Group: true})

	for client, want := range map[*fake.Client]int{phone: 2, guild: 1} {
		err := client.WaitForActivity(ctx, want-1, 0)
		if err != nil {
			t.Fatal(err)
		}
	}

	stop()

	err := stopped(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}

	for client, want := range map[*fake.Client][]messaging.Address{phone: {group, alice}, guild: {"1@discord"}} {
		answers := client.Sent()

		got := make([]messaging.Address, 0, len(answers))
		for _, sent := range answers {
			got = append(got, sent.To)
		}

		slices.Sort(got)

		if !slices.Equal(got, want) {
			t.Errorf("answered in %v, want %v", got, want)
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
