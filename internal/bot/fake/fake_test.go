package fake_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const alice messaging.Address = "51900000001@s.whatsapp.net"

// errRejected stands in for a send the service refused.
var errRejected = errors.New("rejected")

func TestUnpairedConnectFails(t *testing.T) {
	t.Parallel()

	client := fake.NewUnpaired()

	err := client.Connect(t.Context(), func(messaging.Event) {})

	var ended *messaging.SessionEndedError
	if !errors.As(err, &ended) || ended.Reason != messaging.NotPaired {
		t.Fatalf("Connect() error = %v, want reason not_paired", err)
	}

	if client.Connected() {
		t.Error("an unpaired client is connected")
	}
}

func TestEventsReachHandlerOnlyWhileConnected(t *testing.T) {
	t.Parallel()

	client := fake.New()

	var got []messaging.Event

	client.Deliver(messaging.Message{Sender: alice, Text: "before connect"})

	err := client.Connect(t.Context(), func(evt messaging.Event) { got = append(got, evt) })
	if err != nil {
		t.Fatal(err)
	}

	msg := client.Deliver(messaging.Message{Sender: alice, Text: "!help"})
	client.EndSession(messaging.LoggedOut, "401")
	client.Disconnect()
	client.Deliver(messaging.Message{Sender: alice, Text: "after disconnect"})

	want := []messaging.Event{
		messaging.MessageReceived{Message: msg},
		messaging.SessionEnded{Reason: messaging.LoggedOut, Detail: "401", Remedy: fake.Remedy},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("handler got %#v\nwant %#v", got, want)
	}

	if msg.ID == "" || msg.Chat != alice || msg.User != alice || msg.Time.IsZero() {
		t.Errorf("Deliver did not fill a direct message's defaults: %+v", msg)
	}
}

func TestSecondConnectIsRefusedUntilDisconnect(t *testing.T) {
	t.Parallel()

	client := fake.New()

	var first, second int

	err := client.Connect(t.Context(), func(messaging.Event) { first++ })
	if err != nil {
		t.Fatal(err)
	}

	err = client.Connect(t.Context(), func(messaging.Event) { second++ })
	if !errors.Is(err, messaging.ErrAlreadyConnected) {
		t.Fatalf("second Connect() error = %v, want ErrAlreadyConnected", err)
	}

	client.Deliver(messaging.Message{Sender: alice, Text: "one"})
	client.Disconnect()

	err = client.Connect(t.Context(), func(messaging.Event) { second++ })
	if err != nil {
		t.Fatalf("Connect() after Disconnect: %v", err)
	}

	client.Deliver(messaging.Message{Sender: alice, Text: "two"})

	if first != 1 || second != 1 {
		t.Errorf("first handler got %d events, second got %d; want 1 each", first, second)
	}
}

func TestDeliverKeepsGroupChat(t *testing.T) {
	t.Parallel()

	client := fake.New()
	connect(t, client)

	msg := client.Deliver(messaging.Message{Chat: "120363000000000001@g.us", Sender: alice, Group: true, Text: "hi"})
	if msg.Chat != "120363000000000001@g.us" {
		t.Errorf("Chat = %q, want the group", msg.Chat)
	}
}

func TestSendsAreRecorded(t *testing.T) {
	t.Parallel()

	client := fake.New()
	connect(t, client)

	msg := client.Deliver(messaging.Message{Sender: alice, Text: "!latex x"})
	img := messaging.Image{Data: []byte("png"), MIME: "image/png"}

	sent, sendErr := client.SendText(t.Context(), alice, "wait")
	_, editErr := client.EditText(t.Context(), sent, "done")

	err := errors.Join(
		sendErr, editErr,
		client.React(t.Context(), msg, "✅"),
		client.SendImage(t.Context(), alice, img),
	)
	if err != nil {
		t.Fatal(err)
	}

	wantSent := []fake.Sent{{To: alice, Text: "done"}, {To: alice, Image: &img}}
	if got := client.Sent(); !reflect.DeepEqual(got, wantSent) {
		t.Errorf("Sent() = %+v, want %+v", got, wantSent)
	}

	wantReactions := []fake.Reaction{{Chat: alice, MessageID: msg.ID, Emoji: "✅"}}
	if got := client.Reactions(); !reflect.DeepEqual(got, wantReactions) {
		t.Errorf("Reactions() = %+v, want %+v", got, wantReactions)
	}
}

func TestSendFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(*testing.T, *fake.Client)
		want  error
	}{
		{
			name:  "before connect",
			setup: func(*testing.T, *fake.Client) {},
			want:  fake.ErrNotConnected,
		},
		{
			name: "after disconnect",
			setup: func(t *testing.T, client *fake.Client) {
				t.Helper()
				connect(t, client)
				client.Disconnect()
			},
			want: fake.ErrNotConnected,
		},
		{
			name: "failing sends",
			setup: func(t *testing.T, client *fake.Client) {
				t.Helper()
				connect(t, client)
				client.FailSends(errRejected)
			},
			want: errRejected,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client := fake.New()
			testCase.setup(t, client)

			_, sendErr := client.SendText(t.Context(), alice, "x")
			for _, err := range []error{
				sendErr,
				client.SendImage(t.Context(), alice, messaging.Image{}),
				client.React(t.Context(), messaging.Message{Chat: alice, ID: "1"}, "❌"),
			} {
				if !errors.Is(err, testCase.want) {
					t.Errorf("error = %v, want %v", err, testCase.want)
				}
			}

			if len(client.Sent()) != 0 || len(client.Reactions()) != 0 {
				t.Error("a failed send was recorded")
			}
		})
	}
}

func TestFailSendsNilRestoresSends(t *testing.T) {
	t.Parallel()

	client := fake.New()
	connect(t, client)
	client.FailSends(errRejected)
	client.FailSends(nil)

	_, err := client.SendText(t.Context(), alice, "back")
	if err != nil {
		t.Fatalf("SendText() = %v after FailSends(nil)", err)
	}
}

func TestDownload(t *testing.T) {
	t.Parallel()

	client := fake.New()

	got, err := client.Download(t.Context(), &messaging.Media{Kind: messaging.MediaImage, Raw: []byte("jpeg")})
	if err != nil || string(got) != "jpeg" {
		t.Errorf("Download() = %q, %v; want the Raw bytes", got, err)
	}

	_, err = client.Download(t.Context(), &messaging.Media{Kind: messaging.MediaImage, Raw: "not bytes"})
	if !errors.Is(err, fake.ErrForeignMedia) {
		t.Errorf("Download() error = %v, want ErrForeignMedia", err)
	}
}

func TestHandlerMaySendConcurrently(t *testing.T) {
	t.Parallel()

	const deliveries = 50

	client := fake.New()

	var (
		sends sync.WaitGroup
		errs  = make(chan error, deliveries)
	)

	err := client.Connect(t.Context(), func(evt messaging.Event) {
		received, ok := evt.(messaging.MessageReceived)
		if !ok {
			return
		}

		sends.Go(func() {
			_, err := client.SendText(t.Context(), received.Message.Chat, received.Message.Text)
			errs <- err
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	for range deliveries {
		client.Deliver(messaging.Message{Sender: alice, Text: "x"})
	}

	sends.Wait()
	close(errs)

	for sendErr := range errs {
		if sendErr != nil {
			t.Errorf("SendText() = %v", sendErr)
		}
	}

	if count := len(client.Sent()); count != deliveries {
		t.Errorf("recorded %d sends, want %d", count, deliveries)
	}
}

func TestWaitConnectedFollowsConnectAndDisconnect(t *testing.T) {
	t.Parallel()

	client := fake.New()

	waiting, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	err := client.WaitConnected(waiting)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitConnected() before Connect = %v, want deadline exceeded", err)
	}

	connect(t, client)

	err = client.WaitConnected(t.Context())
	if err != nil {
		t.Fatalf("WaitConnected() after Connect = %v", err)
	}

	client.Disconnect()

	waiting, cancel = context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	err = client.WaitConnected(waiting)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitConnected() after Disconnect = %v, want deadline exceeded", err)
	}
}

func TestStallConnectBlocksUntilContextIsDone(t *testing.T) {
	t.Parallel()

	client := fake.New()
	client.StallConnect()

	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)

	go func() { result <- client.Connect(ctx, func(messaging.Event) {}) }()

	select {
	case err := <-result:
		t.Fatalf("Connect() returned %v before its context was done", err)
	case <-time.After(20 * time.Millisecond):
	}

	cancel()

	err := <-result
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Connect() = %v, want context canceled", err)
	}

	if client.Connected() {
		t.Error("a stalled Connect left the client connected")
	}
}

func TestStalledConnectStillDeliversEvents(t *testing.T) {
	t.Parallel()

	client := fake.New()
	client.StallConnect()

	got := make(chan messaging.Event, 1)
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)

	go func() { result <- client.Connect(ctx, func(evt messaging.Event) { got <- evt }) }()

	err := client.WaitDialing(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	client.EndSession(messaging.LoggedOut, "401")

	want := messaging.SessionEnded{Reason: messaging.LoggedOut, Detail: "401", Remedy: fake.Remedy}
	if evt := <-got; evt != want {
		t.Errorf("handler got %#v while dialing, want %#v", evt, want)
	}

	cancel()

	err = <-result
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Connect() = %v, want context canceled", err)
	}

	client.EndSession(messaging.Replaced, "")

	if len(got) != 0 {
		t.Error("an event reached the handler after the dial failed")
	}
}

func TestEmitOnConnectReachesHandlerBeforeConnectReturns(t *testing.T) {
	t.Parallel()

	client := fake.New()
	client.EmitOnConnect(messaging.Connected{}, messaging.SessionEnded{Reason: messaging.LoggedOut})

	var got []messaging.Event

	err := client.Connect(t.Context(), func(evt messaging.Event) { got = append(got, evt) })
	if err != nil {
		t.Fatal(err)
	}

	want := []messaging.Event{messaging.Connected{}, messaging.SessionEnded{Reason: messaging.LoggedOut}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Connect emitted %v, want %v", got, want)
	}
}

func connect(t *testing.T, client *fake.Client) {
	t.Helper()

	err := client.Connect(t.Context(), func(messaging.Event) {})
	if err != nil {
		t.Fatal(err)
	}
}
