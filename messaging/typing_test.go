package messaging_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/risinghq/botkit/messaging"
)

var errRefused = errors.New("refused")

// typist counts the signs it was asked for. The other methods are never called.
type typist struct {
	messaging.Transport

	shown int
	err   error
}

func (t *typist) ShowTyping(context.Context, messaging.Address) error {
	t.shown++

	return t.err
}

func TestTheTypingSignLastsUntilItIsStopped(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		err  error
		want int
	}{
		"renewed": {nil, 3},
		"refused": {errRefused, 1},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				service := &typist{err: test.err}
				chat := messaging.NewChat(service, messaging.Message{Chat: "1@discord"}, messaging.Runtime{
					Ended: func() *messaging.SessionEndedError { return nil },
				})

				stop := chat.ShowTyping(t.Context())

				time.Sleep(10 * time.Second)
				stop()
				time.Sleep(time.Minute)

				if service.shown != test.want {
					t.Errorf("the sign was shown %d times, want %d", service.shown, test.want)
				}
			})
		})
	}
}
