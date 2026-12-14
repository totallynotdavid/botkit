package discord

import (
	"bytes"
	"cmp"
	"slices"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"github.com/totallynotdavid/botkit/internal/ogg"
)

const (
	// pause is how long a person is quiet before what they said is complete.
	pause = 1200 * time.Millisecond
	// maxSpeech is where the bot cuts a person who does not pause.
	maxSpeech = 30 * time.Second
	// minSpeech is the shortest sound worth writing down. Less is a click or a
	// breath.
	minSpeech = 300 * time.Millisecond
)

// utterance is what one person said without a pause.
type utterance struct {
	user    snowflake.ID
	packets [][]byte

	// began and spoke are when the first and the last sound arrived.
	began, spoke time.Time
	// sound is how much of length is not silence.
	length, sound time.Duration
}

// speech cuts what people say at the same time into utterances.
type speech struct {
	open map[snowflake.ID]*utterance
}

func newSpeech() *speech { return &speech{open: make(map[snowflake.ID]*utterance)} }

// hear adds one Opus packet that arrived now. It keeps packet.
func (s *speech) hear(user snowflake.ID, packet []byte, now time.Time) {
	silent := isSilence(packet)
	current := s.open[user]

	if current == nil {
		if silent {
			return
		}

		current = &utterance{user: user, began: now}
		s.open[user] = current
	}

	length := ogg.Length(packet)
	current.packets = append(current.packets, packet)
	current.length += length

	if !silent {
		current.sound += length
		current.spoke = now
	}
}

// finished removes and returns what is complete now, in the order people began.
func (s *speech) finished(now time.Time) []utterance {
	return s.take(func(said *utterance) bool {
		return said.length >= maxSpeech || now.Sub(said.spoke) >= pause
	})
}

// rest removes and returns what people were still saying.
func (s *speech) rest() []utterance {
	return s.take(func(*utterance) bool { return true })
}

func (s *speech) take(complete func(*utterance) bool) []utterance {
	var taken []utterance

	for user, said := range s.open {
		if !complete(said) {
			continue
		}

		delete(s.open, user)

		if said.sound >= minSpeech {
			taken = append(taken, *said)
		}
	}

	slices.SortFunc(taken, func(a, b utterance) int {
		return cmp.Or(a.began.Compare(b.began), cmp.Compare(a.user, b.user))
	})

	return taken
}

// isSilence reports whether packet is the one Discord sends for a few frames
// after a person stops speaking.
func isSilence(packet []byte) bool { return bytes.Equal(packet, []byte{0xF8, 0xFF, 0xFE}) }
