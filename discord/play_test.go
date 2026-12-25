package discord_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/voice"

	"github.com/risinghq/botkit/internal/ogg"
	"github.com/risinghq/botkit/messaging"
)

const playingIn = listening | api.PermissionSpeak

// SetOpusFrameProvider hands the provider to the test, which takes the place of
// disgo's sender.
func (l *line) SetOpusFrameProvider(provider voice.OpusFrameProvider) { l.providers <- provider }

// heard takes packets from provider until it has no more.
func heard(t *testing.T, provider voice.OpusFrameProvider) [][]byte {
	t.Helper()

	var packets [][]byte

	for {
		packet, err := provider.ProvideOpusFrame()
		if errors.Is(err, io.EOF) {
			return packets
		}

		if err != nil {
			t.Fatal(err)
		}

		packets = append(packets, packet)
	}
}

// entered is the bot in a call to play there.
type entered struct {
	messaging.Player

	made *service
	wire *line
}

func enter(t *testing.T) entered {
	t.Helper()

	made, client, wire := inCall(t, playingIn)

	player, err := client.Enter(t.Context(), guildID+"@discord", plain+"@discord")
	if err != nil {
		t.Fatal(err)
	}

	return entered{Player: player, made: made, wire: wire}
}

// song is a second of packets of 20 ms.
func song() [][]byte {
	packets := make([][]byte, 50)
	for i := range packets {
		packets[i] = []byte{0xF8, byte(i)}
	}

	return packets
}

func playing(ctx context.Context, player messaging.Player, audio []byte) <-chan error {
	ended := make(chan error, 1)

	go func() { ended <- player.Play(ctx, audio) }()

	return ended
}

func TestPlaySendsEveryPacketOfTheFile(t *testing.T) {
	t.Parallel()

	player := enter(t)
	wire := player.wire

	people, err := player.Audience(t.Context())
	if err != nil || !slices.Equal(people, []messaging.Address{plain + "@discord"}) {
		t.Fatalf("Audience = %v, %v, want the member without the bot", people, err)
	}

	ended := playing(t.Context(), player, ogg.Opus(song()))
	got := heard(t, next(t, wire.providers))

	if !slices.EqualFunc(got, song(), bytes.Equal) {
		t.Errorf("the call got %d packets that are not those of the file", len(got))
	}

	err = next(t, ended)
	if err != nil {
		t.Errorf("Play = %v, want nil", err)
	}

	player.Leave(t.Context())
	next(t, wire.closed)
}

func TestPlayStopsWhenItIsNoLongerWanted(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		end  func(made *service, cancel context.CancelFunc)
		want error
	}{
		{name: "the track is skipped", end: func(_ *service, cancel context.CancelFunc) { cancel() }, want: context.Canceled},
		{name: "everyone leaves", end: func(made *service, _ context.CancelFunc) { made.move(plain, nil) }, want: messaging.ErrCallOver},
		{name: "the bot is taken out", end: func(made *service, _ context.CancelFunc) { made.move(botID, nil) }, want: messaging.ErrCallOver},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			player := enter(t)
			made, wire := player.made, player.wire

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			ended := playing(ctx, player, ogg.Opus(song()))
			provider := next(t, wire.providers)

			test.end(made, cancel)

			err := next(t, ended)
			if !errors.Is(err, test.want) {
				t.Errorf("Play = %v, want %v", err, test.want)
			}

			if left := heard(t, provider); len(left) != 0 {
				t.Errorf("%d packets can still be sent", len(left))
			}
		})
	}
}

func TestPlayRejectsPacketsOfAnotherLength(t *testing.T) {
	t.Parallel()

	player := enter(t)

	// A packet of 10 ms would play at twice its speed.
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	err := player.Play(ctx, ogg.Opus([][]byte{{0xF0}}))
	if err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Play = %v, want a refusal of the file", err)
	}
}

func TestEnterNeedsThePermissionToSpeak(t *testing.T) {
	t.Parallel()

	_, client, _ := inCall(t, listening)

	_, err := client.Enter(t.Context(), guildID+"@discord", plain+"@discord")
	refusal(t, err, "I need the Speak permission in **voice**")
}
