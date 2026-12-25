package discord_test

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit/messaging"
)

func TestAPrivateChannelIsHiddenFromEveryoneElse(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	_, err := client.CreateChat(t.Context(), at(guildID), at(plain), messaging.ChatSpec{
		Name: "ticket-1", Private: true, Members: []messaging.Address{at(plain)},
	})
	if err != nil {
		t.Fatal(err)
	}

	made := service.made()
	// 1024 is View Channel, which @everyone, the role with the server's ID, loses.
	hidden := `{"type":0,"id":"` + guildID + `","allow":"0","deny":"1024"}`
	invited := `"id":"` + plain + `","allow":"3072"`

	if len(made) != 1 || !strings.Contains(made[0].body, hidden) || !strings.Contains(made[0].body, invited) {
		t.Errorf("made %+v, want %s and %s", made, hidden, invited)
	}
}
