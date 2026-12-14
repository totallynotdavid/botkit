package discord_test

import (
	"net/http"
	"testing"
)

func TestDeletingAChannel(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		channel string
		refusal string
	}{
		"one that is there":             {newChannelID, ""},
		"one that is gone":              {goneChannelID, ""},
		"one the bot may not delete":    {lockedChannelID, "Discord doesn't let me"},
		"one that the server relies on": {rulesChannelID, "needs that channel"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			server := serve(t)
			client, _ := server.connect(t)

			refusal(t, client.DeleteChat(t.Context(), at(guildID), at(test.channel)), test.refusal)

			calls := server.made()
			if len(calls) != 1 || calls[0].method != http.MethodDelete || calls[0].path != "/channels/"+test.channel {
				t.Errorf("Discord was asked for %+v, want the channel deleted", calls)
			}
		})
	}
}
