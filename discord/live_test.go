//go:build live

package discord_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo"
	disgobot "github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgo/voice"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/internal/ogg"
	"github.com/risinghq/botkit/messaging"
)

const (
	// turn is how many packets of 20 ms a speaker plays without a pause.
	turn = 150
	// enough is how many of them must arrive. The network may lose a few.
	enough = turn * 95 / 100
	// packetSize is what a voice at Discord's usual quality takes.
	packetSize = 160
	// liveWait bounds each step that Discord answers.
	liveWait = 30 * time.Second
)

// TestLiveDiscordCall listens to a real encrypted call. One other bot is in it
// and speaks. A second one joins while the client listens, which changes the
// keys of the call, and then both speak at once.
func TestLiveDiscordCall(t *testing.T) { //nolint:paralleltest // One bot account holds one connection.
	server, err := snowflake.Parse(liveSetting(t, "DISCORD_TEST_SERVER"))
	if err != nil {
		t.Fatal(err)
	}

	tokens := strings.Split(liveSetting(t, "DISCORD_TEST_SPEAKERS"), ",")
	if len(tokens) != 2 {
		t.Fatalf("DISCORD_TEST_SPEAKERS has %d tokens, want 2 with a comma between them", len(tokens))
	}

	token := liveSetting(t, discord.KeyToken)
	call := makeCall(t, token, server)
	first, second := connectSpeaker(t, tokens[0]), connectSpeaker(t, tokens[1])

	first.join(t, server, call)

	client := discord.New(token, liveLogger())
	client.HearBots(first.client.ID().String(), second.client.ID().String())

	err = client.Connect(t.Context(), func(messaging.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(client.Disconnect)

	heard := listenLive(t, client, server, first.client.ID())
	heard.wantMet(t, first)

	said := first.speak(1)
	first.wantSaid(t, nextLive(t, heard.spoken), said)

	second.join(t, server, call)
	heard.wantMet(t, second)

	mine, theirs := first.speak(2), second.speak(3)
	both := map[messaging.Address]messaging.CallSpoken{}

	for range 2 {
		spoken := nextLive(t, heard.spoken)
		both[spoken.Speaker.Address] = spoken
	}

	first.wantSaid(t, both[first.address()], mine)
	second.wantSaid(t, both[second.address()], theirs)

	first.leave()
	second.leave()

	err = nextLive(t, heard.ended)
	if err != nil {
		t.Errorf("Listen = %v after everyone left, want nil", err)
	}
}

// TestLiveDiscordPlay plays in a real encrypted call, where one other bot
// listens.
func TestLiveDiscordPlay(t *testing.T) { //nolint:paralleltest // One bot account holds one connection.
	server, err := snowflake.Parse(liveSetting(t, "DISCORD_TEST_SERVER"))
	if err != nil {
		t.Fatal(err)
	}

	tokens := strings.Split(liveSetting(t, "DISCORD_TEST_SPEAKERS"), ",")
	token := liveSetting(t, discord.KeyToken)
	call := makeCall(t, token, server)
	listener := connectSpeaker(t, tokens[0])

	hearCall(t, listener, server, call)
	t.Cleanup(listener.leave)

	client := discord.New(token, liveLogger())
	client.HearBots(listener.client.ID().String())

	err = client.Connect(t.Context(), func(messaging.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(client.Disconnect)

	community := messaging.Address(server.String() + "@discord")
	awaitServer(t, client, community)

	// Discord says who is in the call a moment after it takes them in.
	time.Sleep(time.Second)

	player, err := client.Enter(t.Context(), community, listener.address())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { player.Leave(context.WithoutCancel(t.Context())) })

	said := make([][]byte, turn)
	for index := range said {
		packet := binary.BigEndian.AppendUint16([]byte{0xF8, 4}, uint16(index))
		said[index] = append(packet, bytes.Repeat([]byte{4}, packetSize-len(packet))...)
	}

	arrived := countArrived(listener, said)

	err = player.Play(t.Context(), ogg.Opus(said))
	if err != nil {
		t.Fatalf("Play = %v", err)
	}

	got := nextLive(t, arrived)
	t.Logf("%d of %d packets arrived", got, turn)

	if got < enough {
		t.Errorf("%d of %d packets arrived, want %d", got, turn, enough)
	}
}

// hearCall joins call as listener, muted and able to hear.
func hearCall(t *testing.T, listener *speaker, server, call snowflake.ID) {
	t.Helper()

	ctx, stop := context.WithTimeout(t.Context(), liveWait)
	defer stop()

	listener.conn = listener.client.VoiceManager.CreateConn(server)

	err := listener.conn.Open(ctx, call, true, false)
	if err != nil {
		t.Fatalf("the listener cannot join the call: %v", err)
	}
}

// countArrived reads the call as listener until no more of said can come, and
// sends how many of its packets did.
func countArrived(listener *speaker, said [][]byte) <-chan int {
	arrived := make(chan int, 1)
	missing := make(map[string]bool, len(said))

	for _, packet := range said {
		missing[string(packet)] = true
	}

	// The turn takes three seconds, and the handshake before it a few more.
	deadline := time.Now().Add(liveWait / 2)

	go func() {
		for len(missing) > 0 && time.Now().Before(deadline) {
			err := listener.conn.UDP().SetReadDeadline(deadline)
			if err != nil {
				break
			}

			packet, err := listener.conn.UDP().ReadPacket()
			if err == nil {
				delete(missing, string(packet.Opus))
			}
		}

		arrived <- len(said) - len(missing)
	}()

	return arrived
}

func liveSetting(t *testing.T, name string) string {
	t.Helper()

	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("%s is not set. .github/contributing.md says what the live check needs.", name)
	}

	return value
}

// makeCall makes a voice channel for this run and deletes it at the end.
func makeCall(t *testing.T, token string, server snowflake.ID) snowflake.ID {
	t.Helper()

	discordAPI := rest.New(rest.NewClient(token))
	name := "call-live-" + strconv.FormatInt(time.Now().UnixMilli(), 36)

	made, err := discordAPI.CreateGuildChannel(server, api.GuildVoiceChannelCreate{Name: name}, rest.WithCtx(t.Context()))
	if err != nil {
		t.Fatalf("make a voice channel: %v", err)
	}

	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.WithoutCancel(t.Context()), liveWait)
		defer stop()

		deleteErr := discordAPI.DeleteChannel(made.ID(), rest.WithCtx(ctx))
		if deleteErr != nil {
			t.Errorf("delete the voice channel %s by hand: %v", name, deleteErr)
		}
	})

	return made.ID()
}

// liveLogger shows why a call fails.
func liveLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

// speaker is another bot, for the call.
type speaker struct {
	client *disgobot.Client
	conn   voice.Conn
	plays  chan []byte
}

func connectSpeaker(t *testing.T, token string) *speaker {
	t.Helper()

	newSession, err := theirDave()
	if err != nil {
		t.Fatal(err)
	}

	ready := make(chan struct{}, 1)

	client, err := disgo.New(token,
		disgobot.WithLogger(liveLogger()),
		disgobot.WithGatewayConfigOpts(gateway.WithIntents(gateway.IntentGuilds, gateway.IntentGuildVoiceStates)),
		disgobot.WithVoiceManagerConfigOpts(voice.WithDaveSessionCreateFunc(newSession)),
		disgobot.WithEventListenerFunc(func(*events.Ready) { ready <- struct{}{} }),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithTimeout(t.Context(), liveWait)
	defer stop()

	t.Cleanup(func() {
		closing, closed := context.WithTimeout(context.WithoutCancel(t.Context()), liveWait)
		defer closed()

		client.Close(closing)
	})

	err = client.OpenGateway(ctx)
	if err != nil {
		t.Fatalf("connect a speaker: %v", err)
	}

	// disgo closes the voice connections that exist when this event arrives,
	// which is after OpenGateway returns.
	nextLive(t, ready)

	return &speaker{client: client, plays: make(chan []byte, turn)}
}

// ProvideOpusFrame implements voice.OpusFrameProvider. Without a packet to play
// the speaker is quiet.
func (s *speaker) ProvideOpusFrame() ([]byte, error) {
	select {
	case packet := <-s.plays:
		return packet, nil
	default:
		return nil, nil
	}
}

// Close implements voice.OpusFrameProvider.
func (s *speaker) Close() {}

func (s *speaker) address() messaging.Address {
	return messaging.Address(s.client.ID().String() + "@discord")
}

func (s *speaker) join(t *testing.T, server, call snowflake.ID) {
	t.Helper()

	ctx, stop := context.WithTimeout(t.Context(), liveWait)
	defer stop()

	s.conn = s.client.VoiceManager.CreateConn(server)

	err := s.conn.Open(ctx, call, false, true)
	if err != nil {
		t.Fatalf("speaker %s cannot join the call: %v", s.client.ID(), err)
	}

	s.conn.SetOpusFrameProvider(s)
}

func (s *speaker) leave() {
	ctx, stop := context.WithTimeout(context.Background(), liveWait)
	defer stop()

	s.conn.Close(ctx)
}

// speak plays one turn and returns its packets, no two of which are equal.
// Discord passes on the encrypted sound as it is, so nothing decodes them.
func (s *speaker) speak(mark byte) [][]byte {
	said := make([][]byte, turn)

	for index := range said {
		packet := binary.BigEndian.AppendUint16([]byte{0xF8, mark}, uint16(index))

		said[index] = append(packet, bytes.Repeat([]byte{mark}, packetSize-len(packet))...)
		s.plays <- said[index]
	}

	return said
}

// wantSaid checks that the audio of spoken is what the speaker said.
func (s *speaker) wantSaid(t *testing.T, spoken messaging.CallSpoken, said [][]byte) {
	t.Helper()

	if spoken.Speaker.Address != s.address() {
		t.Errorf("%q spoke, want %s", spoken.Speaker.Address, s.address())
	}

	arrived := 0

	for _, packet := range said {
		if bytes.Contains(spoken.Audio, packet) {
			arrived++
		}
	}

	t.Logf("%d of %d packets of %s arrived", arrived, turn, s.client.ID())

	if arrived < enough {
		t.Errorf("%d of %d packets of %s arrived, want %d", arrived, turn, s.client.ID(), enough)
	}
}

// hearing is a running Listen.
type hearing struct {
	met    chan messaging.Address
	spoken chan messaging.CallSpoken
	ended  chan error
}

// wantMet waits until Listen reports that the speaker is in the call.
func (h hearing) wantMet(t *testing.T, who *speaker) {
	t.Helper()

	select {
	case err := <-h.ended:
		t.Fatalf("Listen = %v before it met %s", err, who.address())
	case met := <-h.met:
		if met != who.address() {
			t.Fatalf("Listen met %s, want %s", met, who.address())
		}
	case <-time.After(liveWait):
		t.Fatalf("Listen did not meet %s", who.address())
	}

	// What people say before handle returned is not kept.
	time.Sleep(settle)
}

func listenLive(t *testing.T, client *discord.Client, server, caller snowflake.ID) hearing {
	t.Helper()

	heard := hearing{
		met:    make(chan messaging.Address, 16),
		spoken: make(chan messaging.CallSpoken, 16),
		ended:  make(chan error, 1),
	}

	community := messaging.Address(server.String() + "@discord")
	user := messaging.Address(caller.String() + "@discord")

	awaitServer(t, client, community)

	go func() {
		heard.ended <- client.Listen(t.Context(), community, user, func(event messaging.CallEvent) error {
			switch event := event.(type) {
			case messaging.CallJoined:
				for _, person := range event.People {
					heard.met <- person.Address
				}
			case messaging.CallSpoken:
				heard.spoken <- event
			}

			return nil
		})
	}()

	return heard
}

// awaitServer waits for Discord to send the server, which it does some time
// after it accepts the connection.
func awaitServer(t *testing.T, client *discord.Client, community messaging.Address) {
	t.Helper()

	deadline := time.Now().Add(liveWait)

	for {
		_, err := client.CommunityName(t.Context(), community)
		if err == nil {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("Discord did not send the server: %v", err)
		}

		time.Sleep(settle)
	}
}

func nextLive[T any](t *testing.T, from <-chan T) T { //nolint:ireturn // T is the caller's own type.
	t.Helper()

	select {
	case got := <-from:
		return got
	case <-time.After(liveWait):
		t.Fatal("nothing came from the call")
	}

	panic("unreachable")
}
