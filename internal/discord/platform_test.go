package discord_test

import (
	"errors"
	"testing"

	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/messaging"
)

func TestAnOperatorNamesSomeoneByIDOrAddress(t *testing.T) {
	t.Parallel()

	parse := discord.Platform().ParseUser

	for raw, want := range map[string]messaging.Address{
		"80351110224678912":         "80351110224678912@discord",
		"80351110224678912@discord": "80351110224678912@discord",
		"3@discord":                 "3@discord",
	} {
		got, err := parse(raw)
		if err != nil || got != want {
			t.Errorf("parse(%q) = %q, %v, want %q", raw, got, err, want)
		}
	}

	// A phone number is all digits too, and must not pass as someone's ID.
	for _, raw := range []string{"", "@discord", "0@discord", "51999999999", "51999999999@s.whatsapp.net", "ana"} {
		got, err := parse(raw)
		if !errors.Is(err, discord.ErrInvalidAddress) {
			t.Errorf("parse(%q) = %q, %v, want ErrInvalidAddress", raw, got, err)
		}
	}
}
