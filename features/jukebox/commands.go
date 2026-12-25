package jukebox

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// maxListed keeps the list of tracks in one message.
const maxListed = 40

func (j *jukebox) commands() []module.Command {
	return []module.Command{
		{
			Name: playCommand, Description: "Play a track in your call",
			Usage:    "play [title], or with a recording attached or quoted",
			Examples: []string{"play morning tide"},
			Params:   []messaging.Param{{Name: titleParam, Description: "Its title"}},
			Does:     []messaging.Action{messaging.JoinCall, messaging.SpeakInCall},
			Run:      j.ask,
		},
		{
			Name: skipCommand, Description: "Vote to skip the track", Usage: skipCommand,
			Params: []messaging.Param{{Name: numberParam, Description: "The track's number"}},
			Run:    j.skip,
		},
		{Name: queueCommand, Description: "Show what comes next", Usage: queueCommand, Run: j.queue},
		{Name: tracksCommand, Description: "List the music I have", Usage: tracksCommand, Run: j.tracks},
		{Name: stopCommand, Description: "Leave the call and empty the queue", Usage: stopCommand, Run: j.leave},
	}
}

// ask queues a track, and joins the call for the first one.
func (j *jukebox) ask(ctx context.Context, req module.Request) error {
	service, err := req.Players()
	if err != nil {
		return err
	}

	next, err := j.load(ctx, req)
	if err != nil {
		return err
	}

	playing, opened, err := j.add(ctx, req.Message.Community, next)
	if err != nil {
		return err
	}

	if !opened {
		return send(ctx, req, fmt.Sprintf("**%s** is in the queue.", next.title))
	}

	return j.join(ctx, req, service, playing)
}

// join enters the call for a new session and starts its queue.
func (j *jukebox) join(
	ctx context.Context, req module.Request, service messaging.Players, playing *session,
) error {
	community := req.Message.Community

	player, err := service.Enter(ctx, community, req.Message.User)
	if err != nil {
		j.release(community, playing)

		return fmt.Errorf("join the call: %w", err)
	}

	err = j.start(ctx, req, player, playing)
	if err != nil {
		j.release(community, playing)
		player.Leave(ctx)
	}

	return err
}

func (j *jukebox) start(
	ctx context.Context, req module.Request, player messaging.Player, playing *session,
) error {
	err := send(ctx, req, "On my way to "+player.Where().Mention+".")
	if err != nil {
		return err
	}

	community := req.Message.Community

	err = req.Chat.Go("play in a call", func(ctx context.Context) error {
		ctx, stop := context.WithCancel(ctx)
		defer stop()

		j.mu.Lock()
		playing.player, playing.stop = player, stop
		j.mu.Unlock()

		return j.run(ctx, community, playing)
	})
	if err != nil {
		return fmt.Errorf("start playing: %w", err)
	}

	return nil
}

// load reads the track that req asks for and converts it.
func (j *jukebox) load(ctx context.Context, req module.Request) (*track, error) {
	title, data, err := j.source(ctx, req)
	if err != nil {
		return nil, err
	}

	sound, err := j.converter.ToMusic(ctx, data)
	if errors.Is(err, media.ErrNoSound) || errors.Is(err, media.ErrUnsupported) {
		return nil, messaging.Refuse("I can't play that: I find no sound in it.")
	}

	if err != nil {
		return nil, fmt.Errorf("convert a track: %w", err)
	}

	return &track{
		title: title, audio: sound.Data, by: req.Message.User, byName: req.Message.PushName,
		chat: req.Chat.Aloud(), prefix: req.Prefix,
	}, nil
}

// source is what was attached or quoted, or else the track of the library that
// was named.
func (j *jukebox) source(ctx context.Context, req module.Request) (title string, data []byte, err error) {
	attached := req.Message.Media
	if attached == nil && req.Message.Quoted != nil {
		attached = req.Message.Quoted.Media
	}

	asked := strings.TrimSpace(req.Args)

	if attached == nil {
		if asked == "" {
			return "", nil, req.Incomplete()
		}

		return j.folder.read(asked)
	}

	data, err = req.Chat.Download(ctx, attached)
	if err != nil {
		return "", nil, fmt.Errorf("download a track: %w", err)
	}

	if asked == "" {
		asked = "a recording of " + req.Message.PushName
	}

	return asked, data, nil
}

// skip ends the track when the one who asked for it says so, or else when most
// listeners do.
func (j *jukebox) skip(ctx context.Context, req module.Request) error {
	j.mu.Lock()
	defer j.mu.Unlock()

	playing := j.open[req.Message.Community]
	if playing == nil || playing.current == nil {
		return messaging.Refuse("I'm playing nothing here.")
	}

	current := playing.current
	if number := strings.TrimSpace(req.Args); number != "" && number != strconv.Itoa(current.number) {
		return messaging.Refuse("That one is over.")
	}

	people, err := listeners(ctx, playing, req.Message.User)
	if err != nil {
		return err
	}

	votes, needed := playing.vote(req.Message.User, people)
	if req.Message.User != current.by && votes < needed {
		return send(ctx, req, fmt.Sprintf("%d of %d votes to skip **%s**.", votes, needed, current.title))
	}

	err = send(ctx, req, fmt.Sprintf("Skipping **%s**.", current.title))
	if err != nil {
		return err
	}

	playing.skip()

	return nil
}

// vote counts member for skipping, and returns how many of people want it and
// how many it takes: more than half of them.
func (s *session) vote(member messaging.Address, people []messaging.Address) (votes, needed int) {
	const half = 2

	s.votes[member] = true

	for _, person := range people {
		if s.votes[person] {
			votes++
		}
	}

	return votes, len(people)/half + 1
}

func (j *jukebox) queue(ctx context.Context, req module.Request) error {
	j.mu.Lock()
	defer j.mu.Unlock()

	playing := j.open[req.Message.Community]
	if playing == nil || playing.current == nil {
		return messaging.Refuse("I'm playing nothing here.")
	}

	lines := []string{"Now: **" + playing.current.title + "**"}
	for i, next := range playing.waiting {
		lines = append(lines, fmt.Sprintf("%d. %s, asked for by %s", i+1, next.title, next.byName))
	}

	return send(ctx, req, strings.Join(lines, "\n"))
}

func (j *jukebox) tracks(ctx context.Context, req module.Request) error {
	_, titles, err := j.folder.titles()
	if err != nil {
		return err
	}

	if len(titles) == 0 {
		return send(ctx, req, "I have no music of my own. Attach a recording to "+req.Prefix+playCommand+".")
	}

	if more := len(titles) - maxListed; more > 0 {
		titles = append(titles[:maxListed], fmt.Sprintf("and %d more", more))
	}

	return send(ctx, req, strings.Join(titles, "\n"))
}

// leave ends the session. Whoever listens alone may end it, and so may whoever
// runs the community.
func (j *jukebox) leave(ctx context.Context, req module.Request) error {
	j.mu.Lock()
	defer j.mu.Unlock()

	playing := j.open[req.Message.Community]
	if playing == nil || playing.stop == nil {
		return messaging.Refuse("I'm playing nothing here.")
	}

	people, err := playing.player.Audience(ctx)
	if err != nil {
		return fmt.Errorf("list the listeners: %w", err)
	}

	if len(people) != 1 || people[0] != req.Message.User {
		err = req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return err
		}
	}

	err = send(ctx, req, "Stopped.")
	if err != nil {
		return err
	}

	playing.stop()

	return nil
}

func send(ctx context.Context, req module.Request, text string) error {
	err := req.Chat.Send(ctx, text)
	if err != nil {
		return fmt.Errorf("answer: %w", err)
	}

	return nil
}
