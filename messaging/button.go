package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Button runs a command when a member presses it. The command runs as the member
// who pressed, as if they had written it, so the permissions, rate limits and
// switches of a command apply.
type Button struct {
	Label string
	// Command is what a press writes, prefix included, such as "!close 12".
	Command string
}

// The limits are those of the strictest service.
const (
	maxButtons       = 10
	maxButtonLabel   = 80
	maxButtonCommand = 64 // bytes
)

// ErrButtons rejects buttons that some service could not show.
var ErrButtons = errors.New("messaging: bad buttons")

func checkButtons(buttons []Button) error {
	if len(buttons) == 0 || len(buttons) > maxButtons {
		return fmt.Errorf("%w: %d buttons, want 1 to %d", ErrButtons, len(buttons), maxButtons)
	}

	seen := make(map[string]bool, len(buttons))

	for _, button := range buttons {
		switch {
		case button.Label == "" || utf8.RuneCountInString(button.Label) > maxButtonLabel:
			return fmt.Errorf("%w: label %q, want 1 to %d characters", ErrButtons, button.Label, maxButtonLabel)
		case button.Command == "" || len(button.Command) > maxButtonCommand:
			return fmt.Errorf("%w: command %q, want 1 to %d bytes", ErrButtons, button.Command, maxButtonCommand)
		case seen[button.Command]:
			return fmt.Errorf("%w: two buttons run %q", ErrButtons, button.Command)
		}

		seen[button.Command] = true
	}

	return nil
}

// buttonText is the message for a service without buttons: the member writes the
// command instead.
func buttonText(text string, buttons []Button) string {
	var out strings.Builder

	out.WriteString(text)
	out.WriteByte('\n')

	for _, button := range buttons {
		fmt.Fprintf(&out, "\n%s: %s", button.Label, button.Command)
	}

	return out.String()
}

// Buttons is an optional Transport interface for a service with buttons.
type Buttons interface {
	SendButtons(ctx context.Context, recipient Address, text string, buttons []Button) error
}

// ButtonReplier is an optional Transport interface for replying to an
// interaction or message with buttons.
type ButtonReplier interface {
	ReplyButtons(ctx context.Context, msg Message, text string, buttons []Button) error
}

// ReplyButtons answers msg with text and buttons under it, or with the commands
// written out when the service has no buttons. It fails with ErrButtons when a
// service could not show them.
func ReplyButtons(ctx context.Context, client Transport, msg Message, text string, buttons []Button) error {
	err := checkButtons(buttons)
	if err != nil {
		return err
	}

	service, err := ServiceFor(client, msg.Chat)
	if err != nil {
		return err
	}

	if replier, ok := service.(ButtonReplier); ok {
		return replier.ReplyButtons(ctx, msg, text, buttons) //nolint:wrapcheck // the caller names the operation.
	}

	if sender, ok := service.(Buttons); ok {
		return sender.SendButtons(ctx, msg.Chat, text, buttons) //nolint:wrapcheck // the caller names the operation.
	}

	_, err = ReplyText(ctx, service, msg, buttonText(text, buttons))

	return err
}
