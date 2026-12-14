package discord

import (
	"slices"
	"testing"
	"time"

	"github.com/disgoorg/snowflake/v2"
)

// frame is the length of every packet here, as it is of Discord's.
const frame = 20 * time.Millisecond

func TestSpeechIsCutAtPauses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// Someone makes before packets of sound, is quiet, and makes after more.
		before int
		quiet  time.Duration
		after  int
		// want are the packets of each utterance.
		want []int
	}{
		{name: "a short gap stays inside", before: 50, quiet: time.Second, after: 50, want: []int{100}},
		{name: "a pause ends it", before: 50, quiet: pause, after: 50, want: []int{50, 50}},
		{name: "a click is dropped", before: 5, quiet: pause, after: 50, want: []int{50}},
		{name: "a long speech is cut", before: 2000, want: []int{1500, 500}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			heard := newSpeech()
			now := time.Now()

			var said []utterance

			talk := func(packets int) {
				for range packets {
					now = now.Add(frame)
					said = append(said, heard.finished(now)...)
					heard.hear(1, []byte{0xF8, 1}, now)
				}
			}

			talk(test.before)

			now = now.Add(test.quiet)

			talk(test.after)

			got := make([]int, 0, len(test.want))
			for _, one := range append(said, heard.rest()...) {
				got = append(got, len(one.packets))
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("utterances have %v packets, want %v", got, test.want)
			}
		})
	}
}

func TestSilenceIsNotSpeech(t *testing.T) {
	t.Parallel()

	heard := newSpeech()
	for range 100 {
		heard.hear(1, []byte{0xF8, 0xFF, 0xFE}, time.Now())
	}

	said := heard.rest()
	if len(said) != 0 {
		t.Errorf("got %d utterances from silence", len(said))
	}
}

func TestPeopleWhoSpeakAtOnceStayApart(t *testing.T) {
	t.Parallel()

	heard := newSpeech()
	now := time.Now()

	for range 50 {
		now = now.Add(frame)
		heard.hear(2, []byte{0xF8, 2}, now)
		heard.hear(1, []byte{0xF8, 1}, now.Add(time.Millisecond))
	}

	said := heard.finished(now.Add(2 * pause))

	order := make([]snowflake.ID, 0, len(said))

	for _, one := range said {
		order = append(order, one.user)

		for _, packet := range one.packets {
			if snowflake.ID(packet[1]) != one.user {
				t.Fatalf("user %d is given a packet of user %d", one.user, packet[1])
			}
		}
	}

	if !slices.Equal(order, []snowflake.ID{2, 1}) {
		t.Errorf("speakers = %v, want 2 and then 1", order)
	}
}
