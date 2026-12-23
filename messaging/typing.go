package messaging

import (
	"context"
	"time"
)

// typingEvery is how often ShowTyping renews the sign. Telegram takes it away
// after 5 seconds, sooner than Discord.
const typingEvery = 4 * time.Second

// Typist is an optional Transport interface for a service that shows people that
// the bot is writing. The service takes the sign away when the bot's message
// arrives, or after a few seconds.
type Typist interface {
	ShowTyping(ctx context.Context, chat Address) error
}

// ShowTyping shows that the bot is writing until stop is called, which an app
// does before it sends the answer and whenever it gives up. It does nothing on a
// service that is no Typist. An answer does not depend on the sign, so one that
// the service refuses is not reported, and not tried again.
func (c *Chat) ShowTyping(ctx context.Context) (stop func()) {
	service, err := ServiceFor(c.client, c.msg.Chat)
	if err != nil || c.check() != nil {
		return func() {}
	}

	typist, ok := service.(Typist)
	if !ok {
		return func() {}
	}

	ctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})

	go func() {
		defer close(stopped)

		renew := time.NewTicker(typingEvery)
		defer renew.Stop()

		for typist.ShowTyping(ctx, c.msg.Chat) == nil {
			select {
			case <-ctx.Done():
				return
			case <-renew.C:
			}
		}
	}()

	return func() {
		cancel()
		<-stopped
	}
}
