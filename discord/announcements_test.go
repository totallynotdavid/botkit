package discord_test

import (
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/messaging"
)

const newsID = "210"

func TestTheChannelForAnnouncements(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		channels []object
		want     string
		says     string
	}{
		"by its name": {
			[]object{channel("211", newsChannel, "releases"), channel("212", textChannel, "Announcements")}, "212", "",
		},
		"the only announcement channel": {[]object{channel(newsID, newsChannel, "news")}, newsID, ""},
		"two announcement channels": {
			[]object{channel(newsID, newsChannel, "news"), channel("211", newsChannel, "releases")}, "", "don't know which",
		},
		"two with the name": {
			[]object{channel("212", textChannel, "announcements"), channel("213", textChannel, "announcements")},
			"", "more than one channel",
		},
		"none": {nil, "", "don't know which"},
		"one the bot cannot write in": {
			[]object{readOnly(channel(newsID, newsChannel, "news"))}, "", "Send Messages permission in **news**",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service := serve(t)
			service.channels = test.channels
			client, _ := service.connect(t)

			got, err := client.FindAnnouncements(t.Context(), at(guildID))
			refusal(t, err, test.says)

			if got.Address != at(test.want) {
				t.Errorf("found %+v, want %q", got, test.want)
			}
		})
	}
}

func TestOnlyNewsReachesTheServersThatFollowAChannel(t *testing.T) {
	t.Parallel()

	news := channel(newsID, newsChannel, "news")
	long := strings.Repeat("a", 2001)

	tests := map[string]struct {
		send      func(client messaging.Transport) error
		holdsBack bool
		want      int
	}{
		"a published text": {func(client messaging.Transport) error {
			return messaging.Publish(t.Context(), client, at(newsID), "Game night")
		}, false, 1},
		"a published text in two messages": {func(client messaging.Transport) error {
			return messaging.Publish(t.Context(), client, at(newsID), long)
		}, false, 2},
		"a reply": {func(client messaging.Transport) error {
			_, err := client.SendText(t.Context(), at(newsID), "Done")

			return err //nolint:wrapcheck // the test reads it.
		}, false, 0},
		"a text published in a chat": {func(client messaging.Transport) error {
			return messaging.Publish(t.Context(), client, at(lobbyID), "Game night")
		}, false, 0},
		// The channel has the text, so an error would have it sent again.
		"a text Discord holds back": {func(client messaging.Transport) error {
			return messaging.Publish(t.Context(), client, at(newsID), long)
		}, true, 1},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service := serve(t)
			service.channels = []object{news}
			service.holdsBack = test.holdsBack
			client, _ := service.connect(t)

			err := test.send(client)
			if err != nil {
				t.Fatal(err)
			}

			var passedOn int

			for _, made := range service.made() {
				if made.path == "/channels/"+newsID+"/messages/1/crosspost" {
					passedOn++
				}
			}

			if passedOn != test.want {
				t.Errorf("passed on %d messages, want %d; calls: %+v", passedOn, test.want, service.made())
			}
		})
	}
}
