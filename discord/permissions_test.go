package discord_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"strconv"
	"testing"
	"time"

	api "github.com/disgoorg/disgo/discord"

	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/messaging"
)

// everyday is what any bot that works in a server needs.
const everyday = api.PermissionViewChannel | api.PermissionSendMessages | api.PermissionSendMessagesInThreads |
	api.PermissionAttachFiles | api.PermissionAddReactions | api.PermissionReadMessageHistory

// advice is a log line that carries a link.
type advice struct {
	Server  string `json:"server"`
	Missing string `json:"missing"`
	Link    string `json:"link"`
}

// advised passes on the log lines that carry a link.
type advised chan advice

func (a advised) Write(line []byte) (int, error) {
	var said advice

	err := json.Unmarshal(line, &said)
	if err == nil && said.Link != "" {
		a <- said
	}

	return len(line), nil
}

func (a advised) next(t *testing.T) advice {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	select {
	case said := <-a:
		return said
	case <-ctx.Done():
		t.Fatal("the bot logged no link")

		return advice{}
	}
}

func TestTheBotAsksForThePermissionsOfItsCommands(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		offers []messaging.CommandSpec
		has    api.Permissions
		asks   api.Permissions
		// missing is what the bot says the server withholds, or nothing.
		missing string
	}{
		"commands that act on the community": {
			offers: []messaging.CommandSpec{
				{Name: "kick", Scope: messaging.OnlyCommunity, Does: []messaging.Action{messaging.KickMember}},
				{Name: "create", Scope: messaging.OnlyCommunity, Does: []messaging.Action{messaging.ArrangeChats}},
				{Name: "places", Scope: messaging.OnlyCommunity, Does: []messaging.Action{messaging.ArrangeChats}},
			},
			has:     everyday | api.PermissionKickMembers,
			asks:    everyday | api.PermissionKickMembers | api.PermissionManageChannels,
			missing: "Manage Channels",
		},
		"a command that plays in a call": {
			offers: []messaging.CommandSpec{{
				Name: "play", Scope: messaging.OnlyCommunity,
				Does: []messaging.Action{messaging.JoinCall, messaging.SpeakInCall},
			}},
			has:     everyday,
			asks:    everyday | api.PermissionConnect | api.PermissionSpeak,
			missing: "Connect, Speak",
		},
		"a command that only answers": {
			offers: []messaging.CommandSpec{{Name: "ping"}},
			has:    api.PermissionViewChannel | api.PermissionSendMessages | api.PermissionAttachFiles,
			asks:   everyday, missing: "Send Messages in Threads, Add Reactions, Read Message History",
		},
		"a bot for direct messages": {offers: []messaging.CommandSpec{{Name: "start", Scope: messaging.OnlyDirect}}},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service := serve(t)
			service.botPermissions = test.has
			logged := make(advised, 2)

			client := discord.New(validToken, slog.New(slog.NewJSONHandler(logged, nil)))
			client.UseServer(service.url)
			client.OfferCommands(test.offers)

			err := client.Connect(t.Context(), func(messaging.Event) {})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(client.Disconnect)

			// The two lines come in either order.
			said := map[string]advice{}

			first := logged.next(t)
			said[first.Server] = first

			if test.missing != "" {
				second := logged.next(t)
				said[second.Server] = second

				if said["Test"].Missing != test.missing {
					t.Errorf("missing = %q, want %q", said["Test"].Missing, test.missing)
				}

				checkLink(t, said["Test"].Link, guildID, test.asks)
			}

			checkLink(t, said[""].Link, "", test.asks)
		})
	}
}

func checkLink(t *testing.T, link, server string, asks api.Permissions) {
	t.Helper()

	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}

	query := parsed.Query()
	if parsed.Host+parsed.Path != "discord.com/oauth2/authorize" || query.Get("client_id") != botID ||
		query.Get("scope") != "bot applications.commands" || query.Get("guild_id") != server ||
		query.Get("permissions") != strconv.FormatInt(int64(asks), 10) {
		t.Errorf("link = %q, want server %q and permissions %d", link, server, asks)
	}
}
