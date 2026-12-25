package jukebox_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/jukebox"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	owner = "owner"
	ana   = "ana"
	luis  = "luis"
)

// tone is a WAV file of a tenth of a second of a note.
func tone(hertz float64) []byte {
	const rate, samples = 8000, 800

	data := make([]byte, 0, 2*samples)
	for i := range samples {
		value := int16(10000 * math.Sin(2*math.Pi*hertz*float64(i)/rate))
		data = binary.LittleEndian.AppendUint16(data, uint16(value)) //nolint:gosec // the bits of the sample.
	}

	file := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(36+len(data))) //nolint:gosec // it is small.
	file = append(file, "WAVEfmt "...)
	// The format: 16 bytes of it, PCM, one channel, 16 bits.
	file = binary.LittleEndian.AppendUint32(file, 16)
	file = binary.LittleEndian.AppendUint16(file, 1)
	file = binary.LittleEndian.AppendUint16(file, 1)
	file = binary.LittleEndian.AppendUint32(file, rate)
	file = binary.LittleEndian.AppendUint32(file, 2*rate)
	file = binary.LittleEndian.AppendUint16(file, 2)
	file = binary.LittleEndian.AppendUint16(file, 16)
	file = append(file, "data"...)
	file = binary.LittleEndian.AppendUint32(file, uint32(len(data))) //nolint:gosec // it is small.

	return append(file, data...)
}

// room is a server with the jukebox, which has two tracks, and ana and luis in
// the call.
func room(t *testing.T) *botkittest.Room {
	t.Helper()

	_, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}

	folder := t.TempDir()
	for file, hertz := range map[string]float64{"Morning Tide.wav": 440, "Evening Tide.wav": 880} {
		err = os.WriteFile(filepath.Join(folder, file), tone(hertz), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	made := botkittest.NewServer(t, botkit.Bot{
		Name: "jukebox", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{jukebox.New},
	}, botkittest.Setting("JUKEBOX_DIR", folder))
	made.Gather(ana, luis)

	return made
}

func said(t *testing.T, answer botkittest.Answer, want ...string) {
	t.Helper()

	for _, part := range want {
		if !strings.Contains(answer.Text(), part) {
			t.Fatalf("the bot said %q, want %q in it", answer.Text(), part)
		}
	}
}

func silent(t *testing.T, made *botkittest.Room) {
	t.Helper()

	if made.Playing() != nil {
		t.Fatal("the bot still plays")
	}
}

func TestTheQueuePlaysInOrderAndTheBotLeaves(t *testing.T) {
	t.Parallel()

	made := room(t)

	said(t, made.Write(ana, "!play morning"), "Now playing **Morning Tide**")

	first := made.Playing()
	if !bytes.HasPrefix(first, []byte("OggS")) {
		t.Fatalf("the bot plays %d bytes that are not Ogg", len(first))
	}

	said(t, made.Write(luis, "!play evening tide"), "**Evening Tide** is in the queue")
	said(t, made.Write(ana, "!queue"), "Now: **Morning Tide**", "1. Evening Tide, asked for by luis")
	said(t, made.FinishPlaying(), "Now playing **Evening Tide**")

	if bytes.Equal(made.Playing(), first) {
		t.Fatal("the second track sounds like the first")
	}

	said(t, made.FinishPlaying(), "That was the last one")
	silent(t, made)
}

func TestSkippingTakesMostListenersOrWhoAsked(t *testing.T) {
	t.Parallel()

	made := room(t)
	announced := made.Write(ana, "!play morning").Messages
	made.Write(ana, "!play evening")

	said(t, made.Write(luis, "!skip"), "1 of 2 votes")

	playing := announced[len(announced)-1]
	said(t, made.Tap(ana, playing, "Skip"), "Skipping **Morning Tide**", "Now playing **Evening Tide**")
	said(t, made.Tap(luis, playing, "Skip"), "That one is over")

	made.Gather(ana, luis, owner)
	said(t, made.Write(luis, "!skip"), "1 of 2 votes")
	said(t, made.Write(owner, "!skip"), "Skipping **Evening Tide**", "That was the last one")
	silent(t, made)
}

func TestARecordingCanBeQuotedAndOnlyListenersControl(t *testing.T) {
	t.Parallel()

	made := room(t)

	said(t, made.Write(owner, "!play morning"), "Join a call first")
	said(t, made.Write(ana, "!play tide"), "Which one")
	said(t, made.Write(ana, "!play noon"), "no track called noon")

	recording := botkittest.Message{Audio: &messaging.Audio{Data: tone(300), MIME: "audio/wav"}}
	said(t, made.Reply(ana, recording, "!play"), "Now playing **a recording of ana**")
	said(t, made.Write(owner, "!play morning"), "Join ")
	made.Write(luis, "!stop")

	if made.Playing() == nil {
		t.Fatal("a listener who is not alone stopped the music")
	}

	said(t, made.Write(owner, "!stop"), "Stopped")
	silent(t, made)
}

func TestTheBotLeavesAnEmptyCall(t *testing.T) {
	t.Parallel()

	made := room(t)
	made.Write(ana, "!play morning")

	said(t, made.Gather(), "Nobody is listening")
	silent(t, made)

	made.Gather(ana)
	said(t, made.Write(ana, "!play evening"), "Now playing **Evening Tide**")
	said(t, made.Write(ana, "!stop"), "Stopped")
	silent(t, made)
}
