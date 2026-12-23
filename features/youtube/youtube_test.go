package youtube_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/youtube"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// program answers as yt-dlp does, from the ID of the video in its arguments.
const program = `#!/bin/sh
if [ -n "$DISCORD_TOKEN$SECRET" ]; then echo "ERROR: got a secret" >&2; exit 1; fi
case "$*" in
*ytsearch5:cats*)
	echo '{"entries": [{"id": "aaaaaaaaaaa", "title": "Cats", "channel": "Ana", "duration": 65}]}' ;;
*ytsearch*) echo '{"entries": []}' ;;
*v=aaaaaaaaaaa)
	echo '{"id": "aaaaaaaaaaa", "title": "Cats", "duration": 65, "language": "es",
		"subtitles": {"live_chat": [], "en": []}, "automatic_captions": {"de": [], "es-orig": [], "es": []}}' ;;
*v=bbbbbbbbbbb) echo '{"id": "bbbbbbbbbbb", "title": "Long", "duration": 1000}' ;;
*v=ccccccccccc) echo '{"id": "ccccccccccc", "title": "Now", "live_status": "is_live"}' ;;
*v=ddddddddddd) echo 'ERROR: [youtube] ddddddddddd: Private video' >&2; exit 1 ;;
*"--sub-langs es-orig "*)
	echo '{"events": [{"segs": [{"utf8": "hola"}, {"utf8": " a\\ntodos"}]}, {}]}' > subtitles.es-orig.json3 ;;
*"--format bv"*) printf video > media.mp4 ;;
*"--format ba"*) printf audio > media ;;
*) echo "ERROR: unexpected $*" >&2; exit 1 ;;
esac
`

func newRoom(t *testing.T) *botkittest.Room {
	t.Helper()

	path := filepath.Join(t.TempDir(), "yt-dlp")

	err := os.WriteFile(path, []byte(program), 0o700) // #nosec G306 -- a program must be executable.
	if err != nil {
		t.Fatal(err)
	}

	return botkittest.NewServer(t, botkit.Bot{
		Name: "viewer", Platforms: []messaging.Platform{discord.Platform()},
		Modules: []module.New{botkittest.Puppet, youtube.Using(path)},
	})
}

func TestAnAIFindsAndReadsVideos(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	// #nosec G101 -- no secret is in them.
	for use, want := range map[string]string{
		`search_youtube {"query": "cats"}`:                                       "Cats | Ana | 1m5s | https://www.youtube.com/watch?v=aaaaaaaaaaa",
		`search_youtube {"query": "nothing"}`:                                    "error: YouTube found nothing.",
		`read_youtube_video {"video": "https://youtu.be/aaaaaaaaaaa?t=3"}`:       "Transcript: hola a todos",
		`read_youtube_video {"video": "bbbbbbbbbbb"}`:                            "(The video has no subtitles, so nobody can read what is said in it.)",
		`read_youtube_video {"video": "https://youtube.com/shorts/ddddddddddd"}`: "Private video",
		`read_youtube_video {"video": "http://localhost/secret"}`:                "error: That is not the link of a YouTube video.",
	} {
		if got := room.Write("ana", "use "+use).Text(); !strings.HasSuffix(got, want) {
			t.Errorf("%s: got %q, want %q at the end", use, got, want)
		}
	}
}

func TestAnAISendsVideos(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	const sends = `use send_youtube_video {"video": "https://www.youtube.com/watch?v=`

	got := room.Write("ana", sends+`aaaaaaaaaaa&list=x", "as": "video"}`)
	if len(got.Messages) != 2 || got.Messages[0].File == nil ||
		string(got.Messages[0].File.Data) != "video" || got.Messages[0].File.Caption != "Cats" {
		t.Errorf("the bot sent %+v, want the video", got.Messages)
	}

	for video, want := range map[string]string{
		`aaaaaaaaaaa", "as": "audio"}`: "Sent the audio of: Cats",
		`bbbbbbbbbbb", "as": "audio"}`: "Sent the audio of: Long",
		`bbbbbbbbbbb", "as": "video"}`: "It lasts 16m40s.",
		`ccccccccccc", "as": "video"}`: "That is a live stream",
		`ddddddddddd", "as": "video"}`: "Private video",
	} {
		if text := room.Write("ana", sends+video).Text(); !strings.Contains(text, want) {
			t.Errorf("%s: got %q, want %q", video, text, want)
		}
	}

	if text := room.Write("ana", sends+`aaaaaaaaaaa", "as": "video"}`).Text(); !strings.Contains(text, "in the last hour") {
		t.Errorf("after the most files, the tool said %q", text)
	}

	if text := room.Write("luis", sends+`aaaaaaaaaaa", "as": "video"}`).Text(); !strings.Contains(text, "Sent") {
		t.Errorf("the files of ana counted for luis: %q", text)
	}
}
