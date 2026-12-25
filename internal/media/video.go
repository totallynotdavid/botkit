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
	// VideoMIME is the MIME type of every converted video.
	VideoMIME = "video/mp4"

	// VideoSeconds is how much of a video is kept.
	VideoSeconds = 180

	videoTimeout = 2 * time.Minute

	// coverFilter picks a frame that shows something, since many videos start black.
	coverFilter = "thumbnail,scale=320:320:force_original_aspect_ratio=decrease"
)

// Video is an MP4 that every service plays in the chat.
type Video struct {
	messaging.Video

	Data []byte
	// Cut is whether the input was longer than VideoSeconds.
	Cut bool
}

// videoStep is one try at a video: the most pixels it is wide, and how much detail
// it loses.
type videoStep struct{ width, loss int }

// ToVideo turns the start of a video into an MP4 of up to most bytes. It is wide
// and sharp when it is short, and less so when it is long.
func (c *Converter) ToVideo(ctx context.Context, input []byte, most int) (video Video, err error) {
	if len(input) == 0 {
		return Video{}, fmt.Errorf("%w: empty input", ErrUnsupported)
	}

	dir, inPath, err := writeInputTemp("botkit-video-", "input.bin", input)
	if err != nil {
		return Video{}, err
	}

	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()

	patient := *c
	patient.timeout = videoTimeout

	data, err := patient.encodeVideo(ctx, dir, inPath, most)
	if err != nil {
		return Video{}, err
	}

	video = Video{Data: data}
	video.Cover = c.cover(ctx, dir)

	// Without ffprobe the video goes without its size and length.
	made, probeErr := c.Probe(ctx, data)
	if probeErr == nil {
		video.Seconds = seconds(made.Duration)
		video.Width, video.Height = uint32(max(made.Width, 0)), uint32(max(made.Height, 0)) // #nosec G115 -- of a small picture.
	}

	given, probeErr := c.Probe(ctx, input)
	if probeErr == nil {
		video.Cut = given.Duration > VideoSeconds+1
	}

	return video, nil
}

// videoSteps are the tries, from the best to the smallest.
func videoSteps() []videoStep {
	return []videoStep{ //nolint:mnd // The fields name them.
		{width: 720, loss: 28}, {width: 640, loss: 30}, {width: 480, loss: 32}, {width: 360, loss: 34},
	}
}

func (c *Converter) encodeVideo(ctx context.Context, dir, inPath string, most int) ([]byte, error) {
	var size int

	for _, step := range videoSteps() {
		data, err := c.runAndRead(ctx, dir, filepath.Join(dir, videoFile), slices.Concat(from(inPath), []string{
			"-map", "0:v:0", "-map", "0:a:0?",
			"-t", strconv.Itoa(VideoSeconds),
			// H.264 takes only even sizes.
			"-vf", fmt.Sprintf("scale='trunc(min(%d,iw)/2)*2':-2", step.width),
			"-c:v", "libx264", "-profile:v", "baseline", "-level", "3.1", "-pix_fmt", "yuv420p",
			"-preset", "veryfast", "-crf", strconv.Itoa(step.loss),
			"-c:a", "aac", "-b:a", "128k", "-ar", "44100", "-ac", "2",
			"-movflags", "+faststart",
			videoFile,
		})...)
		if err != nil && strings.Contains(err.Error(), "matches no streams") {
			return nil, fmt.Errorf("%w: no picture", ErrUnsupported)
		}

		if err != nil {
			return nil, err
		}

		size = len(data)
		if size <= most {
			return data, nil
		}
	}

	return nil, fmt.Errorf("%w: video is %d bytes, limit is %d", ErrTooLarge, size, most)
}

// cover is a picture of the video in dir, or nil when there is none to make.
func (c *Converter) cover(ctx context.Context, dir string) []byte {
	const name = "cover.jpg"

	data, err := c.runAndRead(ctx, dir, filepath.Join(dir, name), slices.Concat(from(videoFile), []string{
		"-vf", coverFilter, "-frames:v", "1", "-q:v", "6", name,
	})...)
	if err != nil {
		return nil
	}

	return data
}
