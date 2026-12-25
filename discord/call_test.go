package discord_test

import (
	"bytes"
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/voice"
	"github.com/disgoorg/godave"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/internal/ogg"
	"github.com/risinghq/botkit/messaging"
)

const (
	voiceID   = "203"
	listening = moderation | api.PermissionViewChannel | api.PermissionConnect | api.PermissionSendMessages
	// settle is for the client to take in what happened.
	settle = 100 * time.Millisecond
	// patience is far more than anything here takes.
	patience = 20 * time.Second
)

var errBroken = errors.New("cannot write")

// line is a made-up voice connection. It follows the bot's voice state as
// disgo's does.
type line struct {
	voice.Conn

	remove  func()
	packets chan *voice.Packet
	closed  chan struct{}
	hangUp  func()
	// providers are those the client set to play.
	providers chan voice.OpusFrameProvider

	mu      sync.Mutex
	channel *snowflake.ID
}

func newLine() *line {
	made := &line{
		packets: make(chan *voice.Packet), closed: make(chan struct{}),
		providers: make(chan voice.OpusFrameProvider, 1),
	}
	made.hangUp = sync.OnceFunc(func() { close(made.closed) })

	return made
}

func (l *line) Open(_ context.Context, channel snowflake.ID, _, _ bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.channel = &channel

	return nil
}

func (l *line) Close(context.Context) {
	l.hangUp()
	l.remove()
}

func (l *line) HandleVoiceStateUpdate(update gateway.EventVoiceStateUpdate) {
	if update.UserID.String() != botID {
		return
	}

	l.mu.Lock()
	l.channel = update.ChannelID
	l.mu.Unlock()

	if update.ChannelID == nil {
		l.hangUp()
		l.remove()
	}
}

func (l *line) ChannelID() *snowflake.ID {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.channel
}

func (l *line) DAVE() godave.Session { return encrypted{} } //nolint:ireturn // voice.Conn says so.

func (l *line) UDP() voice.UDPConn { return receiver{line: l} } //nolint:ireturn // voice.Conn says so.

// UserIDBySSRC gives each person the stream with their own number.
func (l *line) UserIDBySSRC(ssrc uint32) snowflake.ID { return snowflake.ID(ssrc) }

type encrypted struct{ godave.Session }

func (encrypted) Ready() bool { return true }

type receiver struct {
	voice.UDPConn

	line *line
}

func (r receiver) ReadPacket() (*voice.Packet, error) {
	select {
	case packet := <-r.line.packets:
		return packet, nil
	case <-r.line.closed:
		return nil, net.ErrClosed
	}
}

// says plays 400 ms of a person and returns the packets, which hold mark. The
// client has them all by then.
func (l *line) says(t *testing.T, user uint32, mark byte) [][]byte {
	t.Helper()

	said := slices.Repeat([][]byte{{0xF8, mark}}, 20)
	for _, packet := range said {
		l.play(t, user, packet)
	}

	// The client takes this packet, of nobody, only after the last one.
	l.play(t, 0, []byte{0xF8})

	return said
}

func (l *line) play(t *testing.T, user uint32, packet []byte) {
	t.Helper()

	select {
	case l.packets <- &voice.Packet{SSRC: user, Opus: packet}:
	case <-time.After(patience):
		t.Fatal("the client does not read the call")
	}
}

// move puts user in a channel, or out of every call when channel is nil.
func (s *service) move(user string, channel any) {
	s.dispatch("VOICE_STATE_UPDATE", object{
		"guild_id": guildID, "channel_id": channel, "user_id": user, "session_id": "voice" + user,
	})
}

// inCall returns a client that joins calls over a made-up line. One person and
// the bot's own account are in the call.
func inCall(t *testing.T, permissions api.Permissions) (*service, *discord.Client, *line) {
	t.Helper()

	made := serve(t)
	made.botPermissions = permissions

	wire := newLine()
	client, handle, received := made.client(validToken)
	client.UseVoice(func(remove func()) voice.Conn {
		wire.remove = remove

		return wire
	})

	err := client.Connect(t.Context(), handle)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(client.Disconnect)
	await[messaging.Connected](t, received)

	made.move(plain, voiceID)
	made.move(botID, voiceID)
	// The client has seen both once it passes on the message after them.
	made.dispatch("MESSAGE_CREATE", message("1", "are you there?"))
	await[messaging.MessageReceived](t, received)

	return made, client, wire
}

// attendance is a running Listen. The client waits in handle until the test
// answers the event.
type attendance struct {
	events chan messaging.CallEvent
	answer chan struct{}
	ended  chan error
}

func attend(ctx context.Context, client *discord.Client) attendance {
	running := attendance{
		events: make(chan messaging.CallEvent), answer: make(chan struct{}), ended: make(chan error, 1),
	}

	go func() {
		running.ended <- client.Listen(ctx, guildID+"@discord", plain+"@discord", func(event messaging.CallEvent) error {
			running.events <- event

			<-running.answer

			return nil
		})
	}()

	return running
}

// proceed lets the client go on after an event.
func (a attendance) proceed() {
	a.answer <- struct{}{}

	time.Sleep(settle)
}

func next[T any](t *testing.T, from <-chan T) T { //nolint:ireturn // T is the caller's own type.
	t.Helper()

	select {
	case got := <-from:
		return got
	case <-time.After(patience):
		t.Fatal("nothing came")
	}

	panic("unreachable")
}

func wantJoined(t *testing.T, event messaging.CallEvent, user string) {
	t.Helper()

	joined, ok := event.(messaging.CallJoined)
	if !ok {
		t.Fatalf("event = %#v, want a CallJoined", event)
	}

	call := messaging.Entity{Address: voiceID + "@discord", Name: "voice", Mention: "<#" + voiceID + ">"}
	if joined.Call != call {
		t.Errorf("call = %+v, want %+v", joined.Call, call)
	}

	people := []messaging.Entity{{
		Address: messaging.Address(user + "@discord"), Name: "user" + user, Mention: "<@" + user + ">",
	}}
	if !slices.Equal(joined.People, people) {
		t.Errorf("people = %+v, want %+v", joined.People, people)
	}
}

func wantSpoken(t *testing.T, event messaging.CallEvent, user string, packets [][]byte) {
	t.Helper()

	spoken, ok := event.(messaging.CallSpoken)
	if !ok {
		t.Fatalf("event = %#v, want a CallSpoken", event)
	}

	if spoken.Speaker.Address != messaging.Address(user+"@discord") || spoken.MIME != ogg.MIME {
		t.Errorf("%+v spoke in %s, want user %s in %s", spoken.Speaker, spoken.MIME, user, ogg.MIME)
	}

	if !bytes.Equal(spoken.Audio, ogg.Opus(packets)) {
		t.Error("the audio is not what they said")
	}
}

func wantLeft(t *testing.T, running attendance, wire *line) {
	t.Helper()

	err := next(t, running.ended)
	if err != nil {
		t.Errorf("Listen = %v, want nil", err)
	}

	next(t, wire.closed)
}

func TestListenHearsOnlyPeopleWhoWereTold(t *testing.T) {
	t.Parallel()

	made, client, wire := inCall(t, listening)
	running := attend(t.Context(), client)

	wantJoined(t, next(t, running.events), plain)
	wire.says(t, 3, 1) // while the client still tells them
	running.proceed()
	wire.says(t, 2, 2) // from someone the client does not know of

	said := wire.says(t, 3, 3)

	wantSpoken(t, next(t, running.events), plain, said)
	running.proceed()

	made.move(mod, voiceID)
	wantJoined(t, next(t, running.events), mod)
	running.proceed()

	said = wire.says(t, 2, 4)

	wantSpoken(t, next(t, running.events), mod, said)

	// The client is busy while they say their last words and leave, for long
	// enough that its next look at who is there is due.
	said = wire.says(t, 2, 5)

	made.move(plain, nil)
	made.move(mod, nil)
	time.Sleep(5 * settle)
	running.proceed()
	wantSpoken(t, next(t, running.events), mod, said)
	running.proceed()
	wantLeft(t, running, wire)
}

func TestListenEndsWithTheCall(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		end  func(made *service, cancel context.CancelFunc)
	}{
		{name: "the caller stops", end: func(_ *service, cancel context.CancelFunc) { cancel() }},
		{name: "the bot is taken out", end: func(made *service, _ context.CancelFunc) { made.move(botID, nil) }},
		{name: "the bot is moved", end: func(made *service, _ context.CancelFunc) { made.move(botID, "204") }},
		{name: "only the bot is left", end: func(made *service, _ context.CancelFunc) { made.move(plain, nil) }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			made, client, wire := inCall(t, listening)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			running := attend(ctx, client)
			wantJoined(t, next(t, running.events), plain)
			running.proceed()

			test.end(made, cancel)
			wantLeft(t, running, wire)
		})
	}
}

func TestListenLeavesWhenTheCallerCannotGoOn(t *testing.T) {
	t.Parallel()

	_, client, wire := inCall(t, listening)

	err := client.Listen(t.Context(), guildID+"@discord", plain+"@discord",
		func(messaging.CallEvent) error { return errBroken })
	if !errors.Is(err, errBroken) {
		t.Errorf("Listen = %v, want %v", err, errBroken)
	}

	next(t, wire.closed)
}

func TestListenIsRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		user        messaging.Address
		permissions api.Permissions
		want        string
	}{
		{name: "outside a call", user: mod + "@discord", permissions: listening, want: "Join a call first"},
		{
			name: "without Connect", user: plain + "@discord", permissions: listening &^ api.PermissionConnect,
			want: "I need the Connect permission in **voice**",
		},
		{
			name: "without a way to tell people", user: plain + "@discord",
			permissions: listening &^ api.PermissionSendMessages,
			want:        "I need the Send Messages permission in **voice**",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, client, _ := inCall(t, test.permissions)

			err := client.Listen(t.Context(), guildID+"@discord", test.user, func(event messaging.CallEvent) error {
				t.Errorf("event = %#v in a refused call", event)

				return nil
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Listen = %v, want %q", err, test.want)
			}
		})
	}
}

func TestListenIsInOneCallPerServer(t *testing.T) {
	t.Parallel()

	_, client, wire := inCall(t, listening)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	running := attend(ctx, client)
	wantJoined(t, next(t, running.events), plain)

	err := client.Listen(ctx, guildID+"@discord", plain+"@discord", func(messaging.CallEvent) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "already in a call") {
		t.Errorf("a second Listen = %v, want a refusal", err)
	}

	running.proceed()
	cancel()
	wantLeft(t, running, wire)
}
