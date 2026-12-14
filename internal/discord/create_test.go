package discord_test

import (
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
)

func TestAMadeChannelIsReadyToWriteIn(t *testing.T) {
	t.Parallel()

	server := serve(t)
	client, _ := server.connect(t)

	made, err := client.CreateChat(t.Context(), at(guildID), at(mod), "book-club")
	if err != nil {
		t.Fatal(err)
	}

	if made.Name != "book-club" || made.Mention != "<#"+newChannelID+">" || made.Pending {
		t.Errorf("CreateChat() = %+v", made)
	}

	calls := server.made()
	if len(calls) != 1 || !strings.Contains(calls[0].body, `"name":"book-club"`) {
		t.Errorf("Discord was asked for %+v, want the channel", calls)
	}
}

func TestANameDiscordRefusesIsAnswered(t *testing.T) {
	t.Parallel()

	client, _ := serve(t).connect(t)

	_, err := client.CreateChat(t.Context(), at(guildID), at(mod), refusedName)
	refusal(t, err, "doesn't take that name")
}

func TestMakingAChannelTakesThePermission(t *testing.T) {
	t.Parallel()

	client, _ := serve(t).connect(t)

	refusal(t, client.Authorize(t.Context(), at(guildID), at(plain), bot.AddChat, ""), "You need the Manage Channels")
	refusal(t, client.Authorize(t.Context(), at(guildID), at(owner), bot.AddChat, ""), "I need the Manage Channels")
}
