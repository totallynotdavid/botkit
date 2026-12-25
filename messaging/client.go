package messaging

import (
	"context"
	"errors"
	"fmt"
)

// ErrAlreadyConnected is returned by Connect when an earlier Connect has not
// been ended by Disconnect.
var ErrAlreadyConnected = errors.New("already connected")

// Transport is the boundary between the bot runtime and a messaging service.
// whatsapp implements it over whatsmeow, and internal/bot/fake
// implements it in memory for tests and the offline REPL.
type Transport interface {
	// Connect starts the session and reports every event to handle until
	// Disconnect. ctx bounds only the connection attempt; the session runs
	// until Disconnect. It returns a *SessionEndedError with Reason NotPaired
	// when the bot has no account yet, without contacting the service, and
	// ErrAlreadyConnected while a session is running. handle runs on the
	// connection's goroutine, so a slow handle delays every later event.
	Connect(ctx context.Context, handle func(Event)) error
	Disconnect()
	// SendText sends text, which is Markdown. The client rewrites the marks its
	// service shows differently.
	SendText(ctx context.Context, recipient Address, text string) (Sent, error)
	// EditText replaces the text of sent and returns what holds it now, which
	// has other IDs when the new text needs more or fewer messages. A service
	// may refuse to edit an old message.
	EditText(ctx context.Context, sent Sent, text string) (Sent, error)
	SendImage(ctx context.Context, recipient Address, img Image) error
	// DeleteMessage removes msg for everyone in its chat. It refuses when the
	// service does not let the bot, as when it is no admin of the group.
	DeleteMessage(ctx context.Context, msg Message) error
	// React sets emoji as the bot's reaction to msg. An empty emoji removes it.
	React(ctx context.Context, msg Message, emoji string) error
	Download(ctx context.Context, media *Media) ([]byte, error)
}

// Joined is a Transport over several services, such as Discord and WhatsApp.
// What only some services can do is not on the Joined transport but on the
// service that owns the address, so ask ServiceFor before a type assertion.
// Broadcasts and CommandMenu are the exceptions, because they name no address.
type Joined interface {
	Transport
	ServiceFor(address Address) (Transport, error)
}

// ServiceFor returns the service of address: transport itself, unless it is
// Joined.
//
//nolint:ireturn // each service has its own Transport.
func ServiceFor(transport Transport, address Address) (Transport, error) {
	joined, ok := transport.(Joined)
	if !ok {
		return transport, nil
	}

	service, err := joined.ServiceFor(address)
	if err != nil {
		return nil, fmt.Errorf("find the service: %w", err)
	}

	return service, nil
}

// WorkTracker is an optional transport hook for deterministic clients. The
// runtime calls it around accepted message work so an offline runner can tell
// that a silent handler has finished without guessing from elapsed time.
type WorkTracker interface {
	BeginWork()
	EndWork()
}
