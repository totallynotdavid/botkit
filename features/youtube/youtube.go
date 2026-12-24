// Package youtube is the module that lets an AI find YouTube videos, read what
// is said in them, and send them. It needs yt-dlp, and ffmpeg to send a video.
package youtube

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/ratelimit"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	perHour = 6

	maxVideo = 5 * time.Minute
	maxAudio = 20 * time.Minute

	asAudio = "audio"
)

type youtube struct {
	ytdlp

	limit *ratelimit.Limiter
}

// New is a module.New. Without yt-dlp the module has no tools.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	path, err := exec.LookPath("yt-dlp")
	if err == nil {
		return using(path, host)
	}

	host.Log.InfoContext(ctx, "youtube disabled: yt-dlp not found on PATH")

	return module.Module{}, nil
}

// using runs the yt-dlp at path.
func using(path string, host module.Host) (module.Module, error) {
	limit, err := ratelimit.NewLimiter(perHour, time.Hour, time.Hour)
	if err != nil {
		return module.Module{}, fmt.Errorf("set up youtube: %w", err)
	}

	feature := &youtube{ytdlp: ytdlp{path: path, log: host.Log, turns: make(chan struct{}, atOnce)}, limit: limit}

	return module.Module{Name: "youtube", About: "Finds YouTube videos, reads them and sends them.", Tools: []module.Tool{{
		Name:    "search_youtube",
		Unasked: true,
		Description: "Find videos on YouTube. It is free, so use it instead of a web search for anything about a video. " +
			"Give the links exactly as they are.",
		Place: module.InBoth,
		Run:   module.Takes(feature.find),
	}, {
		Name:        "read_youtube_video",
		Unasked:     true,
		Description: "Read what a YouTube video is about and what is said in it, to answer a question or to sum it up.",
		Place:       module.InBoth,
		Run:         module.Takes(feature.read),
	}, {
		Name: "send_youtube_video",
		Description: "Send a YouTube video, or only its audio, as a file in the chat, when someone asks for the file. " +
			"To recommend a video, give its link instead.",
		Place: module.InBoth,
		Run:   module.Takes(feature.send),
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

func (y *youtube) find(ctx context.Context, _ module.Request, asked search) (string, error) {
	videos, err := y.search(ctx, asked.Query)
	if err != nil {
		return "", err
	}

	if len(videos) == 0 {
		return "", messaging.Refuse("YouTube found nothing.")
	}

	lines := make([]string, 0, len(videos))
	for at := range videos {
		found := &videos[at]
		lines = append(lines, fmt.Sprintf("%s | %s | %s | https://www.youtube.com/watch?v=%s",
			found.Title, found.Channel, found.length(), found.ID))
	}

	return untrusted + strings.Join(lines, "\n"), nil
}

func (y *youtube) read(ctx context.Context, _ module.Request, asked choice) (string, error) {
	id, err := idOf(asked.Video)
	if err != nil {
		return "", err
	}

	return y.describe(ctx, id)
}

func (y *youtube) send(ctx context.Context, req module.Request, asked delivery) (string, error) {
	video, err := idOf(asked.Video)
	if err != nil {
		return "", err
	}

	allowance := y.limit.Check(string(req.Message.User))
	if !allowance.Allowed {
		return "", messaging.Refuse("They got %d files from YouTube in the last hour. The next one can go in %s.",
			perHour, allowance.ResetAfter.Round(time.Minute))
	}

	if asked.As == asAudio {
		return y.sendAudio(ctx, req, video)
	}

	got, data, err := y.download(ctx, video, videoFormat, maxVideo)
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

func (y *youtube) sendAudio(ctx context.Context, req module.Request, id string) (string, error) {
	got, data, err := y.download(ctx, id, audioFormat, maxAudio)
	if err != nil {
		return "", err
	}

	err = req.Chat.SendAudio(ctx, messaging.Audio{Data: data, MIME: "audio/mp4", Seconds: uint32(got.Duration)})
	if errors.Is(err, messaging.ErrNoAudio) {
		return "", messaging.Refuse("Audio can't be sent here.")
	}

	if err != nil {
		return "", fmt.Errorf("send the audio: %w", err)
	}

	return "Sent the audio of: " + got.Title, nil
}

var videoID = regexp.MustCompile(`^[\w-]{11}$|(?:youtu\.be/|/shorts/|/live/|/embed/|[?&]v=)([\w-]{11})(?:[^\w-]|$)`)

// idOf takes a link or an ID. yt-dlp gets only the ID, because it would open any
// other address too.
func idOf(video string) (string, error) {
	video = strings.TrimSpace(video)

	found := videoID.FindStringSubmatch(video)
	if found == nil {
		return "", messaging.Refuse("That is not the link of a YouTube video.")
	}

	if found[1] == "" {
		return video, nil
	}

	return found[1], nil
}
