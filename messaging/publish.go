package messaging

import "context"

// Publisher is an optional Transport interface for a service where a chat can
// have followers elsewhere, such as a Discord announcement channel.
type Publisher interface {
	// Publish is SendText that also reaches the followers of recipient. A text
	// that only its followers did not get is no error, so nobody sends it twice.
	Publish(ctx context.Context, recipient Address, text string) error
}

// Publish sends news to recipient through to, and to the chat's followers when
// to is a Publisher. A reply or a log entry belongs in SendText, because what is
// published leaves the community.
func Publish(ctx context.Context, to Transport, recipient Address, text string) error {
	service, err := ServiceFor(to, recipient)
	if err != nil {
		return err
	}

	if publisher, ok := service.(Publisher); ok {
		return publisher.Publish(ctx, recipient, text) //nolint:wrapcheck // the caller names the operation.
	}

	_, err = service.SendText(ctx, recipient, text)

	return err //nolint:wrapcheck // the caller names the operation.
}
