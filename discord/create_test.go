package discord_test

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	api "github.com/disgoorg/disgo/discord"

	"github.com/totallynotdavid/botkit/messaging"
)

func TestAMadeChannelIsReadyToWriteIn(t *testing.T) {
	t.Parallel()

	server := serve(t)
	client, _ := server.connect(t)

	made, err := client.CreateChat(t.Context(), at(guildID), at(mod), messaging.ChatSpec{Name: "book-club"})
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

func TestMembersOnlyReadAChannelForAnnouncements(t *testing.T) {
	t.Parallel()

	server := serve(t)
	client, _ := server.connect(t)

	_, err := client.CreateChat(t.Context(), at(guildID), at(mod), messaging.ChatSpec{Name: "news", Announcements: true})
	if err != nil {
		t.Fatal(err)
	}

	var asked map[string]json.RawMessage

	err = json.Unmarshal([]byte(server.made()[0].body), &asked)
	if err != nil {
		t.Fatal(err)
	}

	var rules []struct {
		ID    string          `json:"id"`
		Allow api.Permissions `json:"allow"`
		Deny  api.Permissions `json:"deny"`
	}

	err = json.Unmarshal(asked["permission_overwrites"], &rules)
	if err != nil {
		t.Fatal(err)
	}

	writes := make(map[string]bool)
	for _, rule := range rules {
		writes[rule.ID] = rule.Allow.Has(api.PermissionSendMessages) && !rule.Deny.Has(api.PermissionSendMessages)
	}

	// The role with the server's own ID is @everyone. Discord exempts
	// administrators from a channel's rules, so their roles need none.
	want := map[string]bool{guildID: false, botID: true, roleBot: true, roleMod: true}
	if !maps.Equal(writes, want) {
		t.Errorf("who writes there is %v, want %v", writes, want)
	}
}

func TestANameDiscordRefusesIsAnswered(t *testing.T) {
	t.Parallel()

	client, _ := serve(t).connect(t)

	_, err := client.CreateChat(t.Context(), at(guildID), at(mod), messaging.ChatSpec{Name: refusedName})
	refusal(t, err, "doesn't take that name")
}

func TestMakingAChannelTakesThePermission(t *testing.T) {
	t.Parallel()

	client, _ := serve(t).connect(t)

	ask := func(actor string) error {
		return client.Authorize(t.Context(), at(guildID), at(actor), messaging.ArrangeChats, "")
	}

	refusal(t, ask(plain), "You need the Manage Channels")
	refusal(t, ask(owner), "I need the Manage Channels")
}
