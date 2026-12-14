package ogg_test

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/ogg"
)

func TestLengthReadsThePacketsFirstBytes(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		packet []byte
		want   time.Duration
	}{
		"what Discord sends, 20 ms":     {[]byte{0x78, 1, 2}, 20 * time.Millisecond},
		"Discord's silence":             {[]byte{0xF8, 0xFF, 0xFE}, 20 * time.Millisecond},
		"the shortest frame":            {[]byte{0x80, 1}, 2500 * time.Microsecond},
		"the longest frame":             {[]byte{0x18, 1}, 60 * time.Millisecond},
		"two frames":                    {[]byte{0x79, 1}, 40 * time.Millisecond},
		"as many frames as it says":     {[]byte{0x7B, 3, 1}, 60 * time.Millisecond},
		"many frames without the count": {[]byte{0x7B}, 0},
		"nothing":                       {nil, 0},
	} {
		if got := ogg.Length(test.packet); got != test.want {
			t.Errorf("%s lasts %s, want %s", name, got, test.want)
		}
	}
}

// page is what a reader sees of one page.
type page struct {
	flags    byte
	position uint64
	packets  [][]byte
}

// read takes file apart as RFC 3533 says.
func read(t *testing.T, file []byte) []page {
	t.Helper()

	const header = 27

	var pages []page

	for sequence := uint32(0); len(file) > 0; sequence++ {
		if !bytes.HasPrefix(file, []byte("OggS\x00")) {
			t.Fatalf("page %d starts with %q", sequence, file[:min(len(file), 5)])
		}

		if got := binary.LittleEndian.Uint32(file[18:]); got != sequence {
			t.Errorf("page %d says it is number %d", sequence, got)
		}

		lacing := file[header : header+int(file[26])]
		body := file[header+len(lacing):]
		found := page{flags: file[5], position: binary.LittleEndian.Uint64(file[6:])}

		var packet []byte

		for _, size := range lacing {
			packet = append(packet, body[:size]...)
			body = body[size:]

			if size < 255 {
				found.packets = append(found.packets, packet)
				packet = nil
			}
		}

		pages = append(pages, found)
		file = body
	}

	return pages
}

func TestAFileHoldsEveryPacket(t *testing.T) {
	t.Parallel()

	const (
		packets     = 600
		perPacket   = 960
		endOfStream = 4
	)

	sent := make([][]byte, 0, packets)

	for i := range packets {
		// The sizes go around 255, where a packet takes one more lacing value.
		packet := bytes.Repeat([]byte{byte(i)}, 253+i%5)
		packet[0] = 0x78
		sent = append(sent, packet)
	}

	pages := read(t, ogg.Opus(sent))
	if len(pages) < 3 || !bytes.HasPrefix(pages[0].packets[0], []byte("OpusHead")) ||
		!bytes.HasPrefix(pages[1].packets[0], []byte("OpusTags")) {
		t.Fatalf("got %d pages, want the two headers and the sound", len(pages))
	}

	var got [][]byte

	for number, sound := range pages[2:] {
		got = append(got, sound.packets...)

		if want := uint64(len(got) * perPacket); sound.position != want {
			t.Errorf("sound page %d ends at sample %d, want %d", number, sound.position, want)
		}
	}

	if !slices.EqualFunc(got, sent, bytes.Equal) {
		t.Errorf("the %d packets came back as %d packets or changed", len(sent), len(got))
	}

	if pages[len(pages)-1].flags&endOfStream == 0 {
		t.Error("the last page does not end the stream")
	}
}

// The sums are those of a file ffmpeg reads without a warning. A decoder drops a
// page whose sum is wrong, and nothing else would show it.
func TestThePagesCarryTheirChecksum(t *testing.T) {
	t.Parallel()

	const at = 22

	file := ogg.Opus([][]byte{{0xF8, 0xFF, 0xFE}})

	for number, want := range []uint32{0xa1a9919a, 0x00e04129, 0xddb09329} {
		if got := binary.LittleEndian.Uint32(file[at:]); got != want {
			t.Errorf("page %d has the sum %#x, want %#x", number, got, want)
		}

		file = file[bytes.Index(file[1:], []byte("OggS"))+1:]
	}
}
