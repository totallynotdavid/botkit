// Package youtube is the module that lets an AI find YouTube videos, read what
// is said in them, and send them. It needs yt-dlp, and ffmpeg to send a video.
package youtube

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/ratelimit"
	"github.com/risinghq/botkit/internal/youtube"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	perHour = 6

	moduleName = "youtube"
	about      = "Finds YouTube videos, reads them and sends them."

	searchResults = 5

	maxDescription = 800
	maxTranscript  = 12_000

	maxVideo = 5 * time.Minute
	maxAudio = 20 * time.Minute

	asAudio = "audio"

	// Together they stay within messaging.SmallestLimits. Every platform plays H.264 and AAC.
	videoFormat = "bv[vcodec^=avc1][filesize<8M]+ba[ext=m4a][filesize<2M]/b[ext=mp4][vcodec^=avc1][filesize<10M]"
	audioFormat = "ba[ext=m4a][filesize<10M]"
)

type feature struct {
	videos *youtube.Client
	limit  *ratelimit.Limiter
}

// New is a module.New. Without yt-dlp the module has no tools.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	path := youtube.Find()
	if path != "" {
		return using(path, host)
	}

	host.Log.InfoContext(ctx, "youtube disabled: yt-dlp not found on PATH")

	return module.Module{Name: moduleName, About: about, Needs: "yt-dlp on the server"}, nil
}

// using runs the yt-dlp at path.
func using(path string, host module.Host) (module.Module, error) {
	limit, err := ratelimit.NewLimiter(perHour, time.Hour, time.Hour)
	if err != nil {
		return module.Module{}, fmt.Errorf("set up youtube: %w", err)
	}

	made := &feature{videos: youtube.New(path, host.Log), limit: limit}

	return module.Module{Name: moduleName, About: about, Tools: []module.Tool{{
		Name:    "search_youtube",
		Unasked: true,
		Description: "Find videos on YouTube. It is free, so use it instead of a web search for anything about a video. " +
			"Give the links exactly as they are.",
		Place: module.InBoth,
		Run:   module.Takes(made.find),
	}, {
		Name:        "read_youtube_video",
		Unasked:     true,
		Description: "Read what a YouTube video is about and what is said in it, to answer a question or to sum it up.",
		Place:       module.InBoth,
		Run:         module.Takes(made.read),
	}, {
		Name: "send_youtube_video",
		Description: "Send a YouTube video, or only its audio, as a file in the chat, when someone asks for the file. " +
			"To recommend a video, give its link instead.",
		Place: module.InBoth,
		Run:   module.Takes(made.send),
	}}}, nil
}

type search struct {
	Query string `about:"What to look for, in a few words"`
}

type choice struct {
	Video string `about:"The link of the video"`
}

type delivery struct {
	Video string `about:"The link of the video"`
	As    string `about:"What to send"          choices:"video,audio"`
}

func (f *feature) find(ctx context.Context, _ module.Request, asked search) (string, error) {
	videos, err := f.videos.Search(ctx, asked.Query, searchResults)
	if err != nil {
		return "", err
	}

	if len(videos) == 0 {
		return "", messaging.Refuse("YouTube found nothing.")
	}

	lines := make([]string, 0, len(videos))
	for at := range videos {
		found := &videos[at]
		lines = append(lines, fmt.Sprintf("%s | %s | %s | %s", found.Title, found.Channel, found.Length(), found.Address()))
	}

	return youtube.Untrusted + strings.Join(lines, "\n"), nil
}

func (f *feature) read(ctx context.Context, _ module.Request, asked choice) (string, error) {
	found, err := f.videos.Look(ctx, asked.Video)
	if err != nil {
		return "", err
	}

	spoken := "(The video has no subtitles, so nobody can read what is said in it.)"

	said, err := f.videos.Listen(ctx, found, "")
	if err != nil && !errors.Is(err, youtube.ErrNoCaptions) {
		return "", err
	}

	if err == nil {
		spoken = youtube.Shorten(said.String(), maxTranscript)
	}

	return fmt.Sprintf("%sTitle: %s\nChannel: %s\nUploaded: %s\nLength: %s\nDescription: %s\n\nTranscript: %s", youtube.Untrusted,
		found.Title, found.Channel, found.Uploaded, found.Length(), youtube.Shorten(found.Description, maxDescription), spoken), nil
}

func (f *feature) send(ctx context.Context, req module.Request, asked delivery) (string, error) {
	_, err := youtube.IDOf(asked.Video)
	if err != nil {
		return "", err
	}

	allowance := f.limit.Check(string(req.Message.User))
	if !allowance.Allowed {
		return "", messaging.Refuse("They got %d files from YouTube in the last hour. The next one can go in %s.",
			perHour, allowance.ResetAfter.Round(time.Minute))
	}

	if asked.As == asAudio {
		return f.sendAudio(ctx, req, asked.Video)
	}

	got, data, err := f.download(ctx, asked.Video, videoFormat, maxVideo)
	if err != nil {
		return "", err
	}

	err = req.Chat.SendFile(ctx, messaging.File{Name: got.ID + ".mp4", MIME: "video/mp4", Data: data, Caption: got.Title})
	if errors.Is(err, messaging.ErrNoFiles) {
		return "", messaging.Refuse("Files can't be sent here.")
	}

	if err != nil {
		return "", fmt.Errorf("send the video: %w", err)
	}

	return "Sent, with its title.", nil
}

func (f *feature) sendAudio(ctx context.Context, req module.Request, video string) (string, error) {
	got, data, err := f.download(ctx, video, audioFormat, maxAudio)
	if err != nil {
		return "", err
	}

	err = req.Chat.SendAudio(ctx, messaging.Audio{Data: data, MIME: "audio/mp4", Seconds: uint32(got.Seconds)})
	if errors.Is(err, messaging.ErrNoAudio) {
		return "", messaging.Refuse("Audio can't be sent here.")
	}

	if err != nil {
		return "", fmt.Errorf("send the audio: %w", err)
	}

	return "Sent the audio of: " + got.Title, nil
}

func (f *feature) download(ctx context.Context, video, format string, longest time.Duration) (*youtube.Video, []byte, error) {
	found, err := f.videos.Look(ctx, video)
	if err != nil {
		return nil, nil, err
	}

	if found.IsLive() {
		return nil, nil, messaging.Refuse("That is a live stream, so there is no file yet.")
	}

	if found.Length() > longest {
		return nil, nil, messaging.Refuse("It lasts %s. A video can have up to %s, and audio up to %s.",
			found.Length(), maxVideo, maxAudio)
	}

	data, err := f.videos.Download(ctx, found, youtube.Format{Choose: format})

	return found, data, err
}
