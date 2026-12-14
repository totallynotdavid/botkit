package discord_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	api "github.com/disgoorg/disgo/discord"

	"github.com/totallynotdavid/botkit/messaging"
)

func TestAnInviteToTheServerLandsWhereMembersAreGreeted(t *testing.T) {
	t.Parallel()

	server := serve(t)
	server.botPermissions |= api.PermissionCreateInstantInvite
	client, _ := server.connect(t)

	invite, err := client.Invite(t.Context(), at(guildID), at(guildID))
	if err != nil {
		t.Fatal(err)
	}

	if invite.Link != "https://discord.gg/"+inviteCode || invite.Lasts != 7*24*time.Hour {
		t.Errorf("Invite() = %+v", invite)
	}

	calls := server.made()
	if len(calls) != 1 || calls[0].path != "/channels/"+lobbyID+"/invites" ||
		!strings.Contains(calls[0].body, `"max_age":604800`) {
		t.Errorf("Discord was asked for %+v, want a week's invite to the lobby", calls)
	}
}

func TestInvitingTakesThePermission(t *testing.T) {
	t.Parallel()

	client, _ := serve(t).connect(t)

	ask := func(actor, target string) error {
		return client.Authorize(t.Context(), at(guildID), at(actor), messaging.InvitePeople, at(target))
	}

	refusal(t, ask(plain, lobbyID), "You need the Create Invite")
	refusal(t, ask(owner, "999"), "no longer here")
	refusal(t, ask(owner, guildID), "")

	_, err := client.Invite(t.Context(), at(guildID), at(lobbyID))
	refusal(t, err, "Create Invite")
}

func TestTheListHasOnlyChannelsTheBotSees(t *testing.T) {
	t.Parallel()

	server := serve(t)
	hidden := channel("210", textChannel, "hidden")
	hidden["permission_overwrites"] = []object{{"id": roleBot, "type": 0, "allow": "0", "deny": "1024"}}
	server.channels = []object{hidden}
	client, _ := server.connect(t)

	chats, err := client.ListChannels(t.Context(), at(guildID))
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(chats))
	for _, chat := range chats {
		names = append(names, chat.Name)
	}

	if !slices.Equal(names, []string{"general", "twin", "twin"}) {
		t.Errorf("the list has %q, want the text channels the bot sees", names)
	}
}
