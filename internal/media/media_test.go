package media_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/risinghq/botkit/internal/media"
)

func runFFmpegFixture(t *testing.T, args ...string) []byte {
	t.Helper()

	dir := t.TempDir()
	outPath := filepath.Join(dir, args[len(args)-1])
	args[len(args)-1] = outPath

	// #nosec G204 -- test helper invoking local ffmpeg with fixed synthetic inputs.
	cmd := exec.CommandContext(t.Context(), "ffmpeg", append([]string{"-y"}, args...)...)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg fixture failed: %v\n%s", err, out)
	}

	// #nosec G304 -- outPath is inside t.TempDir().
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	return data
}

func assertStickerCanvas(t *testing.T, info media.Info, size, limit int) {
	t.Helper()

	if size == 0 || size > limit {
		t.Errorf("sticker size = %d, want 1..%d", size, limit)
	}

	if !strings.HasPrefix(info.VideoCodec, "webp") {
		t.Errorf("VideoCodec = %q, want webp*", info.VideoCodec)
	}

	if info.Width != media.CanvasSize || info.Height != media.CanvasSize {
		t.Errorf("dimensions = %dx%d, want %dx%d", info.Width, info.Height, media.CanvasSize, media.CanvasSize)
	}
}

func TestToStickerStaticImage(t *testing.T) {
	t.Parallel()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	png := runFFmpegFixture(t,
		"-f", "lavfi", "-i", "color=c=blue:s=800x400:d=0.1",
		"-frames:v", "1", "fixture.png",
	)

	sticker, err := converter.ToSticker(t.Context(), png, "image/png")
	if err != nil {
		t.Fatalf("ToSticker() error = %v", err)
	}

	if sticker.Animated || sticker.MIME != media.StickerMIME {
		t.Fatalf("got Animated=%v MIME=%q, want false %q", sticker.Animated, sticker.MIME, media.StickerMIME)
	}

	info, err := converter.Probe(t.Context(), sticker.Data)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}

	assertStickerCanvas(t, info, len(sticker.Data), media.MaxStaticBytes)
}

func TestToStickerAnimatedVideo(t *testing.T) {
	t.Parallel()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	clip := runFFmpegFixture(t,
		"-f", "lavfi", "-i", "testsrc=duration=8:size=320x240:rate=15",
		"-pix_fmt", "yuv420p", "clip.mp4",
	)

	sticker, err := converter.ToSticker(t.Context(), clip, "video/mp4")
	if err != nil {
		t.Fatalf("ToSticker() error = %v", err)
	}

	if !sticker.Animated || !bytes.Contains(sticker.Data, []byte("ANIM")) {
		t.Error("expected animated WebP sticker with ANIM chunk")
	}

	info, err := converter.Probe(t.Context(), sticker.Data)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}

	assertStickerCanvas(t, info, len(sticker.Data), media.MaxAnimatedBytes)

	if info.Duration <= 0 || info.Duration > 6.5 {
		t.Errorf("duration = %.2fs, want (0, 6.5s]", info.Duration)
	}
}

func TestToVideoFitsInWhatAServiceTakes(t *testing.T) {
	t.Parallel()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	clip := runFFmpegFixture(t,
		"-f", "lavfi", "-i", "testsrc=duration=2:size=1281x721:rate=15",
		"-f", "lavfi", "-i", "sine=duration=2", "-c:v", "libvpx", "-b:v", "1M", "clip.webm",
	)

	video, err := converter.ToVideo(t.Context(), clip, 16<<20)
	if err != nil {
		t.Fatal(err)
	}

	assertPlays(t, converter, video)

	smaller, err := converter.ToVideo(t.Context(), clip, len(video.Data)-1)
	if err != nil {
		t.Fatal(err)
	}

	if smaller.Width >= video.Width {
		t.Errorf("the smaller video is %d wide, want less than %d", smaller.Width, video.Width)
	}

	_, err = converter.ToVideo(t.Context(), clip, 1)
	if !errors.Is(err, media.ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}

func assertPlays(t *testing.T, converter *media.Converter, video media.Video) {
	t.Helper()

	info, err := converter.Probe(t.Context(), video.Data)
	if err != nil {
		t.Fatal(err)
	}

	if info.VideoCodec != "h264" || info.AudioCodec != "aac" {
		t.Errorf("the video is %+v, want H.264 and AAC", info)
	}

	if video.Width != 720 || video.Seconds != 2 || video.Cut {
		t.Errorf("the video is told as %+v, want 720 wide, 2 seconds and whole", video.Video)
	}
}

func TestToStickerRejectsUnsupportedMIME(t *testing.T) {
	t.Parallel()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	_, err = converter.ToSticker(context.Background(), []byte("%PDF-1.4"), "application/pdf")
	if !errors.Is(err, media.ErrUnsupported) {
		t.Errorf("err = %v, want ErrUnsupported", err)
	}
}

func TestToOggOpus(t *testing.T) {
	t.Parallel()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	wav := runFFmpegFixture(t,
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-ac", "2", "-ar", "44100", "tone.wav",
	)

	audio, err := converter.ToOggOpus(t.Context(), wav)
	if err != nil {
		t.Fatalf("ToOggOpus() error = %v", err)
	}

	if audio.MIME != media.OpusMIME || audio.Seconds < 1 {
		t.Fatalf("got MIME=%q Seconds=%d, want %q >=1", audio.MIME, audio.Seconds, media.OpusMIME)
	}

	info, err := converter.Probe(t.Context(), audio.Data)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}

	if info.AudioCodec != "opus" || info.Channels != 1 || info.SampleRate != 48000 {
		t.Errorf("audio = codec=%q %dch %dHz, want opus 1ch 48000Hz", info.AudioCodec, info.Channels, info.SampleRate)
	}

	if !strings.Contains(info.Format, "ogg") {
		t.Errorf("Format = %q, want ogg", info.Format)
	}
}
