package media_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/media"
)

const length = 4 * time.Second

// noisy is a video that no encoder makes small without a loss.
func noisy(t *testing.T) []byte {
	t.Helper()

	return runFFmpegFixture(t,
		"-f", "lavfi", "-i", "testsrc=duration=4:size=1280x720:rate=15,noise=alls=60:allf=t",
		"-f", "lavfi", "-i", "sine=duration=4",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", "noisy.mp4",
	)
}

func TestFitVideoShrinksOnlyWhatIsTooLarge(t *testing.T) {
	t.Parallel()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	clip := noisy(t)

	whole, err := converter.FitVideo(t.Context(), clip, length, len(clip))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(whole.Data, clip) || whole.Width != 1280 || whole.Seconds != 4 || len(whole.Cover) == 0 {
		t.Errorf("a video that fits came changed, or told as %+v", whole.Video)
	}

	assertShrinks(t, converter, clip)
}

func assertShrinks(t *testing.T, converter *media.Converter, clip []byte) {
	t.Helper()

	most := 400_000

	smaller, err := converter.FitVideo(t.Context(), clip, length, most)
	if err != nil {
		t.Fatal(err)
	}

	if len(smaller.Data) > most || smaller.Width != 640 || smaller.Seconds != 4 {
		t.Errorf("the smaller video has %d bytes and is %d wide", len(smaller.Data), smaller.Width)
	}

	_, err = converter.FitVideo(t.Context(), clip, length, 1000)
	if !errors.Is(err, media.ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}

func TestToLongSoundFillsTheRoomThatItHas(t *testing.T) {
	t.Parallel()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	clip := noisy(t)

	rich, err := converter.ToLongSound(t.Context(), clip, length, 1<<20)
	if err != nil {
		t.Fatal(err)
	}

	most := 12_000

	plain, err := converter.ToLongSound(t.Context(), clip, length, most)
	if err != nil {
		t.Fatal(err)
	}

	if rich.MIME != media.OpusMIME || rich.Seconds != 4 || len(plain.Data) > most || len(plain.Data) >= len(rich.Data) {
		t.Errorf("the sounds are %d and %d bytes, want a smaller one of up to %d", len(rich.Data), len(plain.Data), most)
	}

	silent := runFFmpegFixture(t, "-f", "lavfi", "-i", "testsrc=duration=1:size=64x64:rate=5", "silent.mp4")

	_, err = converter.ToLongSound(t.Context(), silent, time.Second, most)
	if !errors.Is(err, media.ErrNoSound) {
		t.Errorf("err = %v, want ErrNoSound", err)
	}
}
