package discord_test

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/messaging"
)

// logBuffer is read while the connection still logs.
type logBuffer struct {
	mu      sync.Mutex
	written bytes.Buffer
}

func (b *logBuffer) Write(line []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.written.Write(line) //nolint:wrapcheck // it never fails.
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.written.String()
}

func TestTheDebugLogHoldsNoSecrets(t *testing.T) {
	t.Parallel()

	const written = "only the lobby reads this"

	service := serve(t)
	logged := &logBuffer{}
	received := make(chan messaging.Event, 16)

	client := discord.New(validToken, slog.New(slog.NewTextHandler(logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	client.UseServer(service.url)

	err := client.Connect(t.Context(), func(event messaging.Event) { received <- event })
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(client.Disconnect)
	await[messaging.Connected](t, received)
	service.dispatch("MESSAGE_CREATE", message("1", written))
	await[messaging.MessageReceived](t, received)

	for _, secret := range []string{validToken, written} {
		if strings.Contains(logged.String(), secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}
