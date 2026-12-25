package yunta_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/internal/yunta"
)

const (
	readCaptions     = "read_youtube_captions"
	sendVideo        = "send_youtube_video"
	stickerOfYouTube = "sticker_from_youtube"

	cats = `{"video": "https://youtu.be/aaaaaaaaaaa"}`
	talk = `{"video": "https://www.youtube.com/watch?v=bbbbbbbbbbb"}`
	live = `{"video": "ccccccccccc"}`

	// ytdlp answers as yt-dlp does, from the ID of the video in its arguments, and
	// with the files beside it. A clip must be of the seconds that a test asks for.
	ytdlp = `#!/bin/sh
here=$(dirname "$0")
case "$*" in
*ytsearch5:cats*)
	echo '{"entries": [{"id": "aaaaaaaaaaa", "title": "Cats", "channel": "Ana", "duration": 65, "view_count": 1200},
		{"id": "ccccccccccc", "title": "Now", "live_status": "is_live"}]}' ;;
*v=aaaaaaaaaaa)
	echo '{"id": "aaaaaaaaaaa", "title": "Cats", "channel": "Ana", "duration": 65, "language": "es", "like_count": 7,
		"upload_date": "20250102", "description": "All of them", "chapters": [{"title": "Milo", "start_time": 61}],
		"subtitles": {"en": []}, "automatic_captions": {"de": [], "es-orig": [], "es": []}}' ;;
*v=bbbbbbbbbbb)
	echo '{"id": "bbbbbbbbbbb", "title": "Talk", "duration": 7384, "subtitles": {"en": []}}' ;;
*v=ccccccccccc) echo '{"id": "ccccccccccc", "title": "Now", "live_status": "is_live"}' ;;
*"--sub-langs es-orig "*) cp "$here/short.json3" subtitles.es-orig.json3 ;;
*"--sub-langs en "*) cp "$here/long.json3" subtitles.en.json3 ;;
*"--download-sections "*)
	case "$*" in *"*61-67 "*) cp "$here/video.mp4" media.mp4 ;; *) echo "ERROR: wrong part: $*" >&2; exit 1 ;; esac ;;
*"--format bv"* | *"--format ba"*) cp "$here/video.mp4" media.mp4 ;;
*) echo "ERROR: unexpected $*" >&2; exit 1 ;;
esac
`
)

// openVideos starts the bot in a group, with a made-up YouTube.
func openVideos(t *testing.T) (*botkittest.Room, *aitest.Model) {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "yt-dlp")
	sentence := strings.Repeat("zebra ", 17)

	for name, data := range map[string][]byte{
		"yt-dlp": []byte(ytdlp),
		"short.json3": []byte(`{"events": [{"tStartMs": 1500, "segs": [{"utf8": "hola"}, {"utf8": " a\ntodos"}]},
			{"tStartMs": 2000, "segs": [{"utf8": "\n"}]}, {"tStartMs": 61200, "segs": [{"utf8": "este es Milo"}]}]}`),
		"long.json3": []byte(`{"events": [` + strings.TrimSuffix(strings.Repeat(
			`{"tStartMs": 5000, "segs": [{"utf8": "`+sentence+`"}]},`, 500), ",") + `]}`),
		"video.mp4": file(t, "video.mp4", "-f", "lavfi", "-i", redSquare, "-f", "lavfi", "-i", beep),
	} {
		err := os.WriteFile(filepath.Join(dir, name), data, 0o700) // #nosec G306 -- a program must be executable.
		if err != nil {
			t.Fatal(err)
		}
	}

	return openGroup(t, yunta.VideoBot(path), unlimited())
}

func TestVideosAreFoundAndDescribed(t *testing.T) {
	t.Parallel()

	room, model := openVideos(t)

	for _, ask := range []struct{ tool, input, want string }{
		{
			"search_youtube", `{"query": "cats"}`,
			"- Cats | Ana | 1:05 | 1200 views | https://www.youtube.com/watch?v=aaaaaaaaaaa\n" +
				"- Now | live | https://www.youtube.com/watch?v=ccccccccccc",
		},
		{
			"about_youtube_video", cats,
			"Cats\nAna | 1:05 | 7 likes | uploaded on 2025-01-02\nhttps://www.youtube.com/watch?v=aaaaaaaaaaa\n" +
				"Chapters:\n- 1:01 Milo\nDescription:\nAll of them",
		},
		{"about_youtube_video", `{"video": "http://localhost/secret"}`, "not the link of a YouTube video"},
		{readCaptions, cats, "a machine that mishears names:\nhola a todos este es Milo"},
		{readCaptions, `{"video": "aaaaaaaaaaa", "moments": true}`, "\n[1s] hola a todos este es Milo"},
		{readCaptions, `{"video": "aaaaaaaaaaa", "language": "fr"}`, "It has them in: es, en."},
		{readCaptions, live, "The video has no captions, so nobody"},
	} {
		expectPart(t, tell(room, model, ana, ask.tool, ask.input), ask.want)
	}
}

func TestALongVideoIsReadAsNotes(t *testing.T) {
	t.Parallel()

	room, model := openVideos(t)

	model.Next(calls(readCaptions, talk), aitest.Says("He greets."), aitest.Says("He leaves."), aitest.Says(done))
	expect(t, room.Write(ana, tag+" what does he say?"), done)

	read := model.Heard().Last()
	expectPart(t, read, "Do not quote from them:\nPart 1 of 2:\nHe greets.\n\nPart 2 of 2:\nHe leaves.")
	expectNoPart(t, read, "zebra")

	moments := tell(room, model, ana, readCaptions, `{"video": "bbbbbbbbbbb", "moments": true}`)
	expectPart(t, moments, "\n[5s] zebra")
	expectPart(t, moments, "this is all that you can read")
}

func TestAVideoIsSentWholeOrAsAudio(t *testing.T) {
	t.Parallel()

	room, model := openVideos(t)

	video := posted(t, room, model, sendVideo, cats).File
	if video == nil || !video.Plays() || video.Caption != "Cats" || video.Video == nil || video.Video.Width != 64 {
		t.Errorf("a video came as %+v, want one that plays, with its title and size", video)
	}

	sound := posted(t, room, model, "send_youtube_audio", cats).Audio
	if sound == nil || sound.VoiceNote || sound.Seconds != 1 {
		t.Errorf("the audio came as %+v, want one for the player", sound)
	}
}

func TestTheHourglassGoesWhenTheVideoIsThere(t *testing.T) {
	t.Parallel()

	room, model := openVideos(t)

	model.Next(calls(sendVideo, cats), aitest.Nothing())

	if got := room.Write(ana, tag+" again"); got.Reaction != "" || got.ReactedTo == "" {
		t.Errorf("the message kept the reaction %q, want the hourglass gone", got.Reaction)
	}
}

func TestAStickerIsCutOutOfAVideo(t *testing.T) {
	t.Parallel()

	room, model := openVideos(t)

	const milo = `{"video": "aaaaaaaaaaa", "start": 61, "name": "Milo"}`

	if made := sticker(t, room, model, stickerOfYouTube, milo); !made.Animated || made.Sound == nil {
		t.Errorf("the sticker moves: %t, and has a sound: %t", made.Animated, made.Sound != nil)
	}

	expectPart(t, tell(room, model, ana, stickerOfYouTube, `{"video": "aaaaaaaaaaa", "start": 65}`), "lasts only 1:05")

	room.Switch("sticker making", false)
	expectPart(t, tell(room, model, ana, stickerOfYouTube, milo), "switched making stickers off")
}

func TestOnlyDownloadsCountForTheHour(t *testing.T) {
	t.Parallel()

	room, model := openVideos(t)

	for _, refused := range []struct{ tool, input, want string }{
		{sendVideo, talk, "It lasts 2:03:04, and a video can have up to 10:00."},
		{"send_youtube_audio", talk, "audio can have up to 1:00:00"},
		{sendVideo, live, "That is a live stream"},
	} {
		expectPart(t, tell(room, model, ana, refused.tool, refused.input), refused.want)
	}

	for download := range 6 {
		expectPart(t, tell(room, model, ana, sendVideo, cats), "Sent the video")

		if t.Failed() {
			t.Fatalf("download %d failed", download+1)
		}
	}

	expectPart(t, tell(room, model, ana, sendVideo, cats), fmt.Sprintf("They got %d files", 6))
	expectPart(t, tell(room, model, "luis", sendVideo, cats), "Sent the video")
}
