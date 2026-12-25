package whatsapp

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"

	"github.com/risinghq/botkit/messaging"
)

//nolint:ireturn // messaging.Event is the sealed set translate maps into.
func Translate(evt any, phone, lid types.JID) (messaging.Event, bool) {
	return translate(evt, self{phone: phone, lid: lid})
}

//nolint:ireturn // the tests drive the logger through whatsmeow's interface.
func NewLogger(log *slog.Logger, module string) waLog.Logger {
	return waLogger{log: log, module: module}
}

// PairOffline makes c's device look paired as own and calls dial in place of
// opening whatsmeow's socket.
func (c *Client) PairOffline(own types.JID, dial func(context.Context) error) {
	c.wa.Store.ID = &own
	c.dial = dial
}

// PairAccepted runs the pairing of an unpaired c whose phone accepts it as own
// at once, without a socket.
func (c *Client) PairAccepted(ctx context.Context, own types.JID, out *os.File) error {
	c.dial = func(context.Context) error {
		c.wa.Store.ID = &own
		c.Dispatch(&events.PairSuccess{ID: own})

		return nil
	}

	return c.pair(ctx, PairOptions{Out: out})
}

// UseGroups makes c read and change groups through server, which answers as
// whatsmeow would.
func (c *Client) UseGroups(server groups) { c.groups = server }

// UseChannels makes c read channels through server, and lets it post in those
// with the given invite codes.
func (c *Client) UseChannels(server newsletters, invites ...string) {
	c.newsletters = server
	c.channels = invites
}

// TextMessage returns what SendText sends, or NotifyText when notified has the
// sender.
func (c *Client) TextMessage(ctx context.Context, recipient types.JID, text string, notified ...types.JID) *waE2E.Message {
	return c.textMessage(ctx, recipient, text, notified...)
}

// Dispatch hands evt to the handlers whatsmeow has registered, as its socket
// would.
func (c *Client) Dispatch(evt any) {
	//nolint:staticcheck // the only way to reach whatsmeow's handlers without a socket.
	c.wa.DangerousInternals().DispatchEvent(evt)
}

func (c *Client) PutLIDMapping(ctx context.Context, lid, phone types.JID) error {
	err := c.lids.PutLIDMapping(ctx, lid, phone)
	if err != nil {
		return fmt.Errorf("put LID mapping: %w", err)
	}

	return nil
}

// Registration returns what c sends WhatsApp to link a new device.
func (c *Client) Registration() *waWa6.ClientPayload { return c.wa.Store.GetClientPayload() }

func (c *Client) IsConnected() bool { return c.wa.IsConnected() }
