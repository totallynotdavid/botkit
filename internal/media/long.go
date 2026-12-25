package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const (
	kilobit     = 1000
	bitsPerByte = 8
	// filled is the percentage of a file that its sound and picture take at most.
	filled = 94

	// longSound is the sound of a long video, and poorest the least that is left for
	// its picture. Under modest, a smaller picture looks better.
	longSound = 64
	poorest   = 50
	modest    = 120

	wide, narrow = 640, 480
)

// ToLongSound turns a sound, or that of a video, into mono Ogg/Opus of up to most
// bytes. The longer it is, the plainer it sounds.
func (c *Converter) ToLongSound(ctx context.Context, input []byte, length time.Duration, most int) (Audio, error) {
	patient := *c
	patient.timeout = videoTimeout

	rate := soundRate(kilobitsFor(length, most))

	sound, err := patient.toOpus(ctx, input, "-map", "0:a:0", "-application", "audio", "-b:a", inKilobits(rate))
	if err != nil && strings.Contains(err.Error(), "matches no streams") {
		return Audio{}, ErrNoSound
	}

	if err != nil {
		return Audio{}, err
	}

	if len(sound.Data) > most {
		return Audio{}, fmt.Errorf("%w: sound is %d bytes, limit is %d", ErrTooLarge, len(sound.Data), most)
	}

	return sound, nil
}

// soundRate is the best rate of a sound that has room for so many kilobits a second.
func soundRate(room int) int {
	rates := []int{64, 48, 32, 24, 16}

	for _, rate := range rates {
		if rate <= room {
			return rate
		}
	}

	return rates[len(rates)-1]
}

// kilobitsFor is how many a second fill a file of most bytes.
func kilobitsFor(length time.Duration, most int) int {
	seconds := max(int(length/time.Second), 1)

	return most / 100 * filled * bitsPerByte / seconds / kilobit
}

func inKilobits(rate int) string { return strconv.Itoa(rate) + "k" }

// FitVideo readies a whole MP4 of H.264 and AAC, which every service plays. It
// makes one of more than most bytes smaller, and leaves another as it is.
func (c *Converter) FitVideo(ctx context.Context, input []byte, length time.Duration, most int) (video Video, err error) {
	if len(input) == 0 {
		return Video{}, fmt.Errorf("%w: empty input", ErrUnsupported)
	}

	dir, inPath, err := writeInputTemp("botkit-video-", "input.mp4", input)
	if err != nil {
		return Video{}, err
	}

	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()

	if len(input) <= most {
		return c.watch(ctx, dir, inPath, input), nil
	}

	outPath := filepath.Join(dir, videoFile)

	data, err := c.shrink(ctx, dir, inPath, outPath, kilobitsFor(length, most))
	if err != nil {
		return Video{}, err
	}

	if len(data) > most {
		return Video{}, fmt.Errorf("%w: video is %d bytes, limit is %d", ErrTooLarge, len(data), most)
	}

	return c.watch(ctx, dir, outPath, data), nil
}

// shrink makes a video that takes so many kilobits a second at most. It knows the
// room beforehand, because a second try at a long video takes minutes.
func (c *Converter) shrink(ctx context.Context, dir, inPath, outPath string, room int) ([]byte, error) {
	room -= longSound
	if room < poorest {
		return nil, fmt.Errorf("%w: only %d kbit/s are left for the picture", ErrTooLarge, room)
	}

	width := wide
	if room < modest {
		width = narrow
	}

	patient := *c
	patient.timeout = videoTimeout

	return patient.runAndRead(ctx, dir, outPath, slices.Concat(from(inPath), playable(width, inKilobits(longSound)), []string{
		"-profile:v", "high",
		"-crf", "26", "-maxrate", inKilobits(room), "-bufsize", inKilobits(2 * room), //nolint:mnd // Two seconds.
		outPath,
	})...)
}

// watch adds what a chat shows of a video before it plays. Without ffprobe the
// video goes without its size and length.
func (c *Converter) watch(ctx context.Context, dir, path string, data []byte) Video {
	video := Video{Data: data, Video: messaging.Video{Cover: c.cover(ctx, dir, path)}}

	made, err := c.Probe(ctx, data)
	if err == nil {
		video.Seconds = seconds(made.Duration)
		video.Width, video.Height = uint32(max(made.Width, 0)), uint32(max(made.Height, 0)) // #nosec G115 -- of a small picture.
	}

	return video
}
