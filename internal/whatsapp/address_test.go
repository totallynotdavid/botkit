package whatsapp_test

import (
	"errors"
	"testing"

	"github.com/totallynotdavid/botkit/internal/whatsapp"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	userJID  messaging.Address = "15551234567@s.whatsapp.net"
	groupJID messaging.Address = "120363000000000011@g.us"
)

func TestParseAddressTrimsAndKeepsTheKind(t *testing.T) {
	t.Parallel()

	user, err := whatsapp.ParseUser(" " + string(userJID) + " ")
	if err != nil || user != userJID {
		t.Errorf("ParseUser() = %q, %v, want %q", user, err, userJID)
	}

	group, err := whatsapp.ParseGroup(string(groupJID))
	if err != nil || group != groupJID {
		t.Errorf("ParseGroup() = %q, %v, want %q", group, err, groupJID)
	}

	_, err = whatsapp.ParseUser(string(groupJID))
	if !errors.Is(err, whatsapp.ErrInvalidAddress) {
		t.Errorf("ParseUser(group) = %v, want ErrInvalidAddress", err)
	}

	_, err = whatsapp.ParseGroup(string(userJID))
	if !errors.Is(err, whatsapp.ErrInvalidAddress) {
		t.Errorf("ParseGroup(user) = %v, want ErrInvalidAddress", err)
	}
}

func TestParseAddressRejectsWhatCanNeverMatchASender(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"",
		"not-a-jid",
		"@s.whatsapp.net",
		"15551234567@",
		"15551234567@s.whatsapp.net@extra",
		"15551234567 @s.whatsapp.net",
		"15551234567:12@s.whatsapp.net",
		"15551234567.1@s.whatsapp.net",
		"15551234567.1:2@s.whatsapp.net",
		"80351110224678912@discord",
	} {
		_, err := whatsapp.ParseUser(raw)
		if !errors.Is(err, whatsapp.ErrInvalidAddress) {
			t.Errorf("ParseUser(%q) = %v, want ErrInvalidAddress", raw, err)
		}

		_, err = whatsapp.ParseGroup(raw)
		if !errors.Is(err, whatsapp.ErrInvalidAddress) {
			t.Errorf("ParseGroup(%q) = %v, want ErrInvalidAddress", raw, err)
		}
	}
}
