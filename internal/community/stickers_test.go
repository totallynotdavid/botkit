package community_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
)

const pngMIME = "image/png"

func buildMediaFixture(t *testing.T, args ...string) []byte {
	t.Helper()

	dir := t.TempDir()
	outPath := filepath.Join(dir, args[len(args)-1])
	args[len(args)-1] = outPath

	// #nosec G204 -- test helper invoking local ffmpeg on synthetic lavfi inputs.
	cmd := exec.CommandContext(t.Context(), "ffmpeg", append([]string{"-y"}, args...)...)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg failed: %v\n%s", err, out)
	}

	// #nosec G304 -- outPath is inside t.TempDir().
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	return data
}

func probeMedia(t *testing.T, data []byte) media.Info {
	t.Helper()

	converter, err := media.New()
	if err != nil {
		t.Fatal(err)
	}

	info, err := converter.Probe(t.Context(), data)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}

	return info
}

func assertStickerReply(t *testing.T, got answer, animated bool, limit int) {
	t.Helper()

	if got.reaction != done || len(got.replies) != 1 || got.replies[0].Sticker == nil {
		t.Fatalf("got %+v, want one sticker reply and %s", got, done)
	}

	sticker := got.replies[0].Sticker
	if sticker.Animated != animated || len(sticker.Data) > limit {
		t.Fatalf("got Animated=%v len=%d, want Animated=%v len<=%d",
			sticker.Animated, len(sticker.Data), animated, limit)
	}

	info := probeMedia(t, sticker.Data)
	if info.Width != media.CanvasSize || info.Height != media.CanvasSize || !strings.HasPrefix(info.VideoCodec, "webp") {
		t.Errorf("probed %+v, want 512x512 webp", info)
	}
}

func TestStickerFromAttachedPNG(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	png := buildMediaFixture(t,
		"-f", "lavfi", "-i", "color=c=green:s=600x300:d=0.1",
		"-frames:v", "1", "sample.png",
	)

	got := chat.delivers(t, messaging.Message{
		Chat:      fake.General,
		Sender:    fake.Ana,
		Group:     true,
		Community: fake.Community,
		Text:      "!sticker",
		Media:     &messaging.Media{Kind: messaging.MediaImage, MIME: pngMIME, Raw: png},
	})

	assertStickerReply(t, got, false, media.MaxStaticBytes)
}

func TestStickerFromQuotedAnimatedGIF(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	gif := buildMediaFixture(t,
		"-f", "lavfi", "-i", "testsrc=duration=3:size=240x180:rate=12",
		"sample.gif",
	)

	got := chat.replies(t, "!sticker", &messaging.Media{Kind: messaging.MediaImage, MIME: "image/gif", Raw: gif})
	assertStickerReply(t, got, true, media.MaxAnimatedBytes)
}

func TestStickerRefusesMissingOrUnsupportedMedia(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)

	for name, media := range map[string]*messaging.Media{
		"no attachment": nil,
		"pdf document":  {Kind: messaging.MediaDocument, MIME: "application/pdf", Raw: []byte("%PDF-1.4")},
	} {
		got := chat.replies(t, "!sticker", media)
		if got.reaction != failed || len(got.replies) != 1 ||
			!strings.Contains(got.replies[0].Text, "image, GIF or short video") {
			t.Errorf("%s got %+v, want visual media refusal", name, got)
		}
	}
}
