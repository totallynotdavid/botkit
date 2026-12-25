// Package ogg puts Opus packets in an Ogg file, as RFC 3533 and RFC 7845
// describe it. It does not decode them, so it needs no codec.
package ogg

import (
	"bytes"
	"encoding/binary"
	"errors"
	"time"
)

// ErrNotOpus says a file is not Ogg with Opus in it.
var ErrNotOpus = errors.New("ogg: not an Ogg Opus file")

const (
	// MIME is the type of the files Opus writes.
	MIME = "audio/ogg; codecs=opus"

	// sampleRate is the clock of an Ogg Opus file, whatever rate the sound had.
	sampleRate = 48000
	channels   = 2
	// preSkip is how many samples a decoder drops while it settles. The packets
	// come from the middle of a call, so the first ones are speech to keep.
	preSkip = 0

	// serial tells the streams of one file apart. These files have one.
	serial = 1

	first = 0x02
	last  = 0x04

	checksumOffset = 22
	checksumSize   = 4
	polynomial     = 0x04c11db7

	// maxSegments is how many lacing values fit in one page.
	maxSegments = 255
	// fullSegment is the lacing value that says a packet goes on.
	fullSegment = 255
)

// Opus returns an Ogg file with packets one after the other.
func Opus(packets [][]byte) []byte {
	file := &writer{}

	file.page(first, 0, [][]byte{head()})
	file.page(0, 0, [][]byte{tags()})

	var (
		pending  [][]byte
		segments int
		position uint64
	)

	for _, packet := range packets {
		needed := len(packet)/fullSegment + 1
		if needed > maxSegments {
			// An Opus packet is at most 61 KB, so this is not one.
			continue
		}

		if segments+needed > maxSegments {
			file.page(0, position, pending)
			pending, segments = nil, 0
		}

		pending = append(pending, packet)
		segments += needed
		position += samples(packet)
	}

	file.page(last, position, pending)

	return file.data
}

// Packets returns the Opus packets of file, which holds one stream.
func Packets(file []byte) ([][]byte, error) {
	// The head and the tags come before the sound.
	const headers = 2

	read := &reader{}

	for len(file) > 0 {
		rest, err := read.page(file)
		if err != nil {
			return nil, err
		}

		file = rest
	}

	if len(read.packets) < headers || !bytes.HasPrefix(read.packets[0], []byte("OpusHead")) {
		return nil, ErrNotOpus
	}

	return read.packets[headers:], nil
}

type reader struct {
	packets [][]byte
	// pending is the start of a packet that goes on.
	pending []byte
}

// page takes the packets of the first page of file and returns what follows it.
func (r *reader) page(file []byte) ([]byte, error) {
	const (
		headerSize = 27
		countAt    = 26
	)

	if len(file) < headerSize || string(file[:4]) != "OggS" {
		return nil, ErrNotOpus
	}

	table := headerSize + int(file[countAt])
	if len(file) < table {
		return nil, ErrNotOpus
	}

	lacing, body := file[headerSize:table], file[table:]

	for _, size := range lacing {
		if len(body) < int(size) {
			return nil, ErrNotOpus
		}

		r.pending = append(r.pending, body[:size]...)
		body = body[size:]

		// A full segment says the packet goes on, also onto the next page.
		if size < fullSegment {
			r.packets, r.pending = append(r.packets, r.pending), nil
		}
	}

	return body, nil
}

// Length is how long packet sounds.
func Length(packet []byte) time.Duration {
	return time.Duration(samples(packet)) * time.Second / sampleRate //nolint:gosec // at most 120 ms.
}

// samples reads the length of packet from its first bytes, as RFC 6716 section
// 3.1 lays them out.
func samples(packet []byte) uint64 {
	if len(packet) == 0 {
		return 0
	}

	const (
		ms10 = sampleRate / 100
		// Each group of configurations starts here.
		hybrid = 12
		celt   = 16
	)

	// The first byte holds the configuration, the stereo flag, and the code of
	// the frame count.
	const (
		configShift = 3
		codeMask    = 0x03

		codeOne  = 0
		codeMany = 3
		// countMask is where codeMany keeps the count, in the second byte.
		countMask = 0x3f
	)

	config, code := packet[0]>>configShift, packet[0]&codeMask

	var frame uint64

	switch {
	case config < hybrid:
		frame = []uint64{ms10, 2 * ms10, 4 * ms10, 6 * ms10}[config%4]
	case config < celt:
		frame = []uint64{ms10, 2 * ms10}[config%2]
	default:
		frame = []uint64{ms10 / 4, ms10 / 2, ms10, 2 * ms10}[config%4]
	}

	switch {
	case code == codeOne:
		return frame
	case code != codeMany:
		return frame + frame
	case len(packet) == 1:
		return 0
	default:
		return frame * uint64(packet[1]&countMask)
	}
}

func head() []byte {
	packet := append([]byte("OpusHead"), 1, channels)
	packet = binary.LittleEndian.AppendUint16(packet, preSkip)
	packet = binary.LittleEndian.AppendUint32(packet, sampleRate)

	// No gain, and the channel layout that needs no table.
	return append(packet, 0, 0, 0)
}

func tags() []byte {
	const vendor = "botkit"

	packet := binary.LittleEndian.AppendUint32([]byte("OpusTags"), uint32(len(vendor)))
	packet = append(packet, vendor...)

	return binary.LittleEndian.AppendUint32(packet, 0)
}

type writer struct {
	data     []byte
	sequence uint32
}

// page adds a page that ends with the last of packets. position is the number
// of samples up to there.
func (w *writer) page(flags byte, position uint64, packets [][]byte) {
	start := len(w.data)

	w.data = append(w.data, "OggS\x00"...)
	w.data = append(w.data, flags)
	w.data = binary.LittleEndian.AppendUint64(w.data, position)
	w.data = binary.LittleEndian.AppendUint32(w.data, serial)
	w.data = binary.LittleEndian.AppendUint32(w.data, w.sequence)
	w.data = append(w.data, make([]byte, checksumSize)...)

	var lacing, body []byte

	for _, packet := range packets {
		for range len(packet) / fullSegment {
			lacing = append(lacing, fullSegment)
		}

		lacing = append(lacing, byte(len(packet)%fullSegment))
		body = append(body, packet...)
	}

	w.data = append(w.data, byte(len(lacing))) //nolint:gosec // Opus ends a page before its table overflows.
	w.data = append(w.data, lacing...)
	w.data = append(w.data, body...)
	w.sequence++

	binary.LittleEndian.PutUint32(w.data[start+checksumOffset:], checksum(w.data[start:]))
}

// checksum is the CRC-32 of RFC 3533. It takes the bits in the order that
// hash/crc32 does not offer.
func checksum(page []byte) uint32 {
	const (
		topBit  = 1 << 31
		topByte = 24
	)

	var sum uint32

	for _, value := range page {
		sum ^= uint32(value) << topByte

		for range 8 {
			if sum&topBit != 0 {
				sum = sum<<1 ^ polynomial
			} else {
				sum <<= 1
			}
		}
	}

	return sum
}
