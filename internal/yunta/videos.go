package yunta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/ratelimit"
	"github.com/risinghq/botkit/internal/youtube"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	videosFeature = "youtube"

	downloadsPerHour = 6

	usualResults = 5
	mostResults  = 10

	maxDescription = 1500

	// The longest that fit in maxVideo and still look and sound right. A video of
	// up to sharpVideo can have a larger picture.
	longestVideo = 10 * time.Minute
	longestAudio = time.Hour
	sharpVideo   = 4 * time.Minute

	hourglass = "⏳"

	videosGuide = `YouTube:
- Anything about a YouTube video goes through the YouTube tools, whether someone gives a link or only describes the video. Never search the web for what a video says, and never pass a YouTube link to another tool.
- When someone names a video without a link, search first. If one result is plainly the one they mean, go on with it. Otherwise list the results and let them choose.
- List results briefly: title, channel, length and link. Copy each link as it is.
- To say what a video is about, to sum it up or to answer a question about it, read its captions. When it has none, say so. Never describe a video by its title alone. Do not quote from notes.
- To send a video or its audio, call the tool at once, without announcing it. When a video is too long, say so and offer its audio or a summary.
- When a tool says not to try again, tell people what it said and stop.`

	clipGuide = `
- When someone wants a sticker of a scene, a line or a meme that exists as a video, look for it on YouTube before you search the web. Find the video, then find the second in its captions with moments, and then make the sticker from about one second before that. When someone gives the time, use it. Do not ask which moment they mean: look for it.
- Besides such a sticker you cannot send a part of a video, or a still picture of it.`
)

// videos is what the bot does with YouTube.
type videos struct {
	client *youtube.Client
	limit  *ratelimit.Limiter
	usage  usage
	log    *slog.Logger

	model     ai.Model
	modelName string
	// converter is nil on a machine without ffmpeg, and then the bot sends nothing.
	converter *media.Converter
	stickers  *stickers
}

// equip finds the yt-dlp at path, which is empty when there is none.
func (v *videos) equip(ctx context.Context, path string) error {
	if path == "" {
		v.log.InfoContext(ctx, "youtube disabled: yt-dlp not found on PATH")

		return nil
	}

	limit, err := ratelimit.NewLimiter(downloadsPerHour, time.Hour, time.Hour)
	if err != nil {
		return fmt.Errorf("limit the downloads: %w", err)
	}

	v.client, v.limit = youtube.New(path, v.log), limit

	return nil
}

// modules are the features that this bot can have on this machine.
func (v *videos) modules() []module.Module {
	if v.client == nil {
		return nil
	}

	feature := module.Module{
		Name: videosFeature, About: "Finds YouTube videos, reads what they say, and sends them or their audio.", Guide: videosGuide,
		Tools: []module.Tool{{
			Name: "search_youtube", Unasked: true,
			Description: "Find videos on YouTube, when someone asks for videos or names one without its link.",
			Place:       module.InBoth, Run: module.Takes(v.find),
		}, {
			Name: "about_youtube_video", Unasked: true,
			Description: "Look up the title, channel, length, views, date, chapters and description of a YouTube video. " +
				"For what is said in it, read its captions.",
			Place: module.InBoth, Run: module.Takes(v.describe),
		}, {
			Name: "read_youtube_captions", Unasked: true,
			Description: "Read what is said in a YouTube video of any length. A very long one comes as notes.",
			Place:       module.InBoth, Run: module.Takes(v.read),
		}},
	}

	if v.converter == nil {
		return []module.Module{feature}
	}

	feature.Guide += clipGuide
	feature.Tools = append(feature.Tools, module.Tool{
		Name: "send_youtube_video", Unasked: true,
		Description: "Send a YouTube video of up to 10 minutes as a video that plays in the chat.",
		Place:       module.InBoth, Run: module.Takes(v.sendVideo),
	}, module.Tool{
		Name: "send_youtube_audio", Unasked: true,
		Description: "Send only the audio of a YouTube video of up to 1 hour, such as a song or a talk.",
		Place:       module.InBoth, Run: module.Takes(v.sendAudio),
	}, module.Tool{
		Name: "sticker_from_youtube", Unasked: true,
		Description: "Make a sticker of 6 seconds of a YouTube video, with their sound, and send it. " +
			"The chat sees it, so do not describe it.",
		Place: module.InBoth, Run: module.Takes(v.sticker),
	})

	return []module.Module{feature}
}

type videoSearch struct {
	Query string `about:"What to look for, in a few words"`
	Count int    `about:"How many results, up to 10. Usually 5" optional:"true"`
}

type chosenVideo struct {
	Video string `about:"The link of the video as someone wrote it, or its ID"`
}

func (v *videos) find(ctx context.Context, _ module.Request, asked videoSearch) (string, error) {
	count := asked.Count
	if count <= 0 {
		count = usualResults
	}

	found, err := v.client.Search(ctx, asked.Query, min(count, mostResults))
	if err != nil {
		return "", err
	}

	if len(found) == 0 {
		return "", messaging.Refuse("YouTube found nothing.")
	}

	lines := make([]string, 0, len(found))
	for index := range found {
		one := &found[index]
		lines = append(lines, "- "+one.Title+" | "+facts(one)+" | "+one.Address())
	}

	return youtube.Untrusted + strings.Join(lines, "\n"), nil
}

func (v *videos) describe(ctx context.Context, _ module.Request, asked chosenVideo) (string, error) {
	found, err := v.client.Look(ctx, asked.Video)
	if err != nil {
		return "", err
	}

	lines := []string{found.Title, facts(found), found.Address()}

	if len(found.Chapters) > 0 {
		lines = append(lines, "Chapters:")
		for _, chapter := range found.Chapters {
			lines = append(lines, "- "+clock(time.Duration(chapter.Start)*time.Second)+" "+chapter.Title)
		}
	}

	if found.Description != "" {
		lines = append(lines, "Description:", youtube.Shorten(found.Description, maxDescription))
	}

	return youtube.Untrusted + strings.Join(lines, "\n"), nil
}

// facts is what YouTube told of a video, which is less after a search.
func facts(video *youtube.Video) string {
	var known []string

	if video.Channel != "" {
		known = append(known, video.Channel)
	}

	switch {
	case video.IsLive():
		known = append(known, "live")
	case video.Length() > 0:
		known = append(known, clock(video.Length()))
	}

	if video.Views > 0 {
		known = append(known, fmt.Sprintf("%d views", video.Views))
	}

	if video.Likes > 0 {
		known = append(known, fmt.Sprintf("%d likes", video.Likes))
	}

	uploaded, err := time.Parse("20060102", video.Uploaded)
	if err == nil {
		known = append(known, "uploaded on "+uploaded.Format(time.DateOnly))
	}

	return strings.Join(known, " | ")
}

// clock writes a length as a player does: 4:05, or 1:02:03.
func clock(length time.Duration) string {
	const sixty = 60

	seconds := int(length / time.Second)
	minutes := seconds / sixty

	if minutes < sixty {
		return fmt.Sprintf("%d:%02d", minutes, seconds%sixty)
	}

	return fmt.Sprintf("%d:%02d:%02d", minutes/sixty, minutes%sixty, seconds%sixty)
}

func (v *videos) sendVideo(ctx context.Context, req module.Request, asked chosenVideo) (string, error) {
	limits, err := req.Chat.Limits()
	if err != nil {
		return "", err
	}

	found, err := v.lookForFile(ctx, asked.Video)
	if err != nil {
		return "", err
	}

	if found.Length() > longestVideo {
		return "", messaging.Refuse("It lasts %s, and a video can have up to %s. Offer its audio, which can have up to %s, or a summary.",
			clock(found.Length()), clock(longestVideo), clock(longestAudio))
	}

	err = v.charge(req)
	if err != nil {
		return "", err
	}

	defer v.busy(ctx, req.Chat)()

	data, err := v.client.Download(ctx, found, pictureOf(found.Length()))
	if err != nil {
		return "", err
	}

	made, err := v.converter.FitVideo(ctx, data, found.Length(), min(maxVideo, limits.File))
	if errors.Is(err, media.ErrTooLarge) {
		return "", messaging.Refuse("That video is too large for this chat. Offer its audio or a summary.")
	}

	if err != nil {
		return "", forgive(ctx, v.log, err, "That video did not convert. Offer its link.")
	}

	err = req.Chat.SendFile(ctx, messaging.File{
		Name: "video.mp4", MIME: media.VideoMIME, Data: made.Data, Caption: found.Title, Video: &made.Video,
	})
	if err != nil {
		return "", err
	}

	return "Sent the video with its title. Nothing more needs saying.", nil
}

func (v *videos) sendAudio(ctx context.Context, req module.Request, asked chosenVideo) (string, error) {
	limits, err := req.Chat.Limits()
	if err != nil {
		return "", err
	}

	found, err := v.lookForFile(ctx, asked.Video)
	if err != nil {
		return "", err
	}

	if found.Length() > longestAudio {
		return "", messaging.Refuse("It lasts %s, and audio can have up to %s. Offer a summary.",
			clock(found.Length()), clock(longestAudio))
	}

	err = v.charge(req)
	if err != nil {
		return "", err
	}

	defer v.busy(ctx, req.Chat)()

	data, err := v.client.Download(ctx, found, youtube.Format{Choose: "ba[abr<=80]/ba"})
	if err != nil {
		return "", err
	}

	sound, err := v.converter.ToLongSound(ctx, data, found.Length(), min(maxVideo, limits.File))
	if err != nil {
		return "", forgive(ctx, v.log, err, "That audio did not convert. Offer the link of the video.")
	}

	err = sendAudio(ctx, req.Chat, &sound, false)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("Sent the audio of %q. The chat shows no title, so name it in one short line.", found.Title), nil
}

type clippedSticker struct {
	attachedSticker
	chosenVideo

	Start int `about:"The second of the video where the sticker starts, such as 83 for 1:23. Without it, the first" optional:"true"`
}

func (v *videos) sticker(ctx context.Context, req module.Request, asked clippedSticker) (string, error) {
	if !v.stickers.switches.On(makingFeature) {
		return "", messaging.Refuse("Your operator switched making stickers off.")
	}

	found, err := v.lookForFile(ctx, asked.Video)
	if err != nil {
		return "", err
	}

	start := max(asked.Start, 0)
	if time.Duration(start)*time.Second >= found.Length() {
		return "", messaging.Refuse("The video lasts only %s.", clock(found.Length()))
	}

	err = v.charge(req)
	if err != nil {
		return "", err
	}

	defer v.busy(ctx, req.Chat)()

	data, err := v.client.Clip(ctx, found, pictureOf(0), start, media.StickerSeconds)
	if err != nil {
		return "", err
	}

	return v.stickers.fromFile(ctx, req, asked.attachedSticker, data, media.VideoMIME)
}

// lookForFile finds a video that has an end, and so a file.
func (v *videos) lookForFile(ctx context.Context, link string) (*youtube.Video, error) {
	found, err := v.client.Look(ctx, link)
	if err != nil {
		return nil, err
	}

	if found.IsLive() || found.Length() == 0 {
		return nil, messaging.Refuse("That is a live stream, so there is no file yet.")
	}

	return found, nil
}

// pictureOf is the file of a video of that length. Every service plays H.264 and AAC.
func pictureOf(length time.Duration) youtube.Format {
	size := "res:480"
	if length > sharpVideo {
		size = "res:360"
	}

	return youtube.Format{Choose: "bv[vcodec^=avc1]+ba[ext=m4a]/b[ext=mp4][vcodec^=avc1]", Prefer: size}
}

// charge counts a download. It comes after what refuses a video, so that a refusal
// costs nobody anything.
func (v *videos) charge(req module.Request) error {
	allowance := v.limit.Check(string(req.Message.User))
	if allowance.Allowed {
		return nil
	}

	return messaging.Refuse("They got %d files from YouTube in the last hour. The next one can go in %s. Do not try again.",
		downloadsPerHour, counted(int(allowance.ResetAfter.Round(time.Minute)/time.Minute), "minute"))
}

// busy shows on the message that its answer takes a while, until the returned
// function is called. Nothing depends on it, so a failure is only logged.
func (v *videos) busy(ctx context.Context, chat *messaging.Chat) func() {
	err := chat.React(ctx, hourglass)
	if err != nil {
		v.log.DebugContext(ctx, "could not show that a download goes on", "error", err)

		return func() {}
	}

	return func() {
		clearing, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
		defer cancel()

		err := chat.React(clearing, "")
		if err != nil {
			v.log.WarnContext(ctx, "could not take the hourglass off a message", "error", err)
		}
	}
}
