package whatsapp

import (
	"errors"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/messaging"
)

// ErrInvalidAddress is wrapped by the error for text that names no WhatsApp
// user or group.
var ErrInvalidAddress = errors.New("invalid WhatsApp JID")

// ParseUser reads a user's JID, such as "51999999999@s.whatsapp.net". A device
// part (":device" or ".device" after the user) is refused: messages are keyed
// without it, so an address with one could never match a sender.
func ParseUser(raw string) (messaging.Address, error) {
	address, server, err := splitJID(raw)
	if err != nil {
		return "", err
	}

	switch server {
	case types.DefaultUserServer, types.HiddenUserServer:
		return address, nil
	default:
		return "", fmt.Errorf("%w: %q is not a user, want a JID ending in @%s or @%s",
			ErrInvalidAddress, address, types.DefaultUserServer, types.HiddenUserServer)
	}
}

// ParseGroup reads a group's JID, such as "120363000000000000@g.us".
func ParseGroup(raw string) (messaging.Address, error) {
	address, server, err := splitJID(raw)
	if err != nil {
		return "", err
	}

	if server != types.GroupServer {
		return "", fmt.Errorf("%w: %q is not a group, want a JID ending in @%s", ErrInvalidAddress, address, types.GroupServer)
	}

	return address, nil
}

// owns reports whether addr is a user, a group or a channel of WhatsApp.
func owns(addr messaging.Address) bool {
	_, server, err := splitJID(string(addr))
	if err != nil {
		return false
	}

	switch server {
	case types.DefaultUserServer, types.HiddenUserServer, types.GroupServer, types.NewsletterServer:
		return true
	default:
		return false
	}
}

func splitJID(raw string) (address messaging.Address, server string, err error) {
	entry := strings.TrimSpace(raw)

	user, server, ok := strings.Cut(entry, "@")
	if !ok || user == "" || server == "" ||
		strings.ContainsAny(entry, " \t\n\r:") || strings.Contains(user, ".") || strings.Contains(server, "@") {
		return "", "", fmt.Errorf("%w: %q", ErrInvalidAddress, entry)
	}

	return messaging.Address(entry), server, nil
}
