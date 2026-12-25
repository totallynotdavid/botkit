// Package jukebox is the module that plays music in a call, from a folder of the
// operator or from what members attach. It needs ffmpeg.
//
// A queue lives in memory, so a restart of the bot empties it.
package jukebox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	name          = "jukebox"
	playCommand   = "play"
	skipCommand   = "skip"
	stopCommand   = "stop"
	queueCommand  = "queue"
	tracksCommand = "tracks"

	titleParam  = "title"
	numberParam = "number"

	folderSetting = "JUKEBOX_DIR"

	// maxWaiting bounds the memory a queue takes.
	maxWaiting = 20
)

type jukebox struct {
	folder    library
	converter *media.Converter
	log       *slog.Logger

	// mu guards open and every session in it.
	mu   sync.Mutex
	open map[messaging.Address]*session
}

// session is the bot playing in the call of one community.
type session struct {
	// player is nil while the bot is on its way into the call.
	player  messaging.Player
	stop    context.CancelFunc
	current *track
	skip    context.CancelFunc
	// votes are those who want current skipped.
	votes   map[messaging.Address]bool
	waiting []*track
	added   int
}

type track struct {
	number int
	title  string
	audio  []byte
	by     messaging.Address
	byName string
	// chat is where it was asked for, and where it is announced.
	chat   *messaging.Chat
	prefix string
}

// New is a module.New. Without ffmpeg on PATH the module registers no commands.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	folder := library(host.Env.String(folderSetting, ""))
	built := module.Module{Name: name, About: "Plays music in a call."}

	converter, err := media.New()
	if err != nil {
		host.Log.InfoContext(ctx, "jukebox disabled: ffmpeg not found on PATH")

		built.Needs = "ffmpeg on the server"

		return built, nil //nolint:nilerr // the bot runs without it.
	}

	feature := &jukebox{
		folder: folder, converter: converter, log: host.Log, open: map[messaging.Address]*session{},
	}

	built.Commands = feature.commands()

	return built, nil
}

// add puts next in the queue of community, and reports whether it opened a
// session, which the caller then has to start.
func (j *jukebox) add(ctx context.Context, community messaging.Address, next *track) (*session, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()

	playing := j.open[community]
	opened := playing == nil

	switch {
	case opened:
		playing = &session{}
		j.open[community] = playing
	case playing.player == nil:
		return nil, false, messaging.Refuse("I'm still getting into the call. Ask again in a moment.")
	case len(playing.waiting) >= maxWaiting:
		return nil, false, messaging.Refuse("The queue is full.")
	default:
		_, err := listeners(ctx, playing, next.by)
		if err != nil {
			return nil, false, err
		}
	}

	playing.added++
	next.number = playing.added
	playing.waiting = append(playing.waiting, next)

	return playing, opened, nil
}

// listeners returns who is in the call of playing, and refuses a member who is
// not.
func listeners(ctx context.Context, playing *session, member messaging.Address) ([]messaging.Address, error) {
	people, err := playing.player.Audience(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the listeners: %w", err)
	}

	if !slices.Contains(people, member) {
		return nil, messaging.Refuse("Join %s first.", playing.player.Where().Mention)
	}

	return people, nil
}

func (j *jukebox) release(community messaging.Address, playing *session) {
	j.mu.Lock()
	defer j.mu.Unlock()

	if j.open[community] == playing {
		delete(j.open, community)
	}
}

// next takes the first track of the queue, with the context it plays under. It
// closes the session when there is none.
func (j *jukebox) next(
	ctx context.Context, community messaging.Address, playing *session,
) (*track, context.Context) {
	j.mu.Lock()
	defer j.mu.Unlock()

	if len(playing.waiting) == 0 {
		delete(j.open, community)

		return nil, ctx
	}

	playing.current, playing.waiting = playing.waiting[0], playing.waiting[1:]
	playing.votes = map[messaging.Address]bool{}

	heard, skip := context.WithCancel(ctx)
	playing.skip = skip

	return playing.current, heard
}

// run plays the queue until it is empty, ctx is done or nobody is left.
func (j *jukebox) run(ctx context.Context, community messaging.Address, playing *session) error {
	defer playing.player.Leave(ctx)
	defer j.release(community, playing)

	var last *track

	for ctx.Err() == nil {
		current, heard := j.next(ctx, community, playing)
		if current == nil {
			return say(ctx, last, "That was the last one. Bye.")
		}

		last = current

		over, err := j.play(ctx, heard, playing, current)
		if err != nil || over {
			return err
		}
	}

	return nil
}

// play announces current and plays it under heard. over is set when the session
// has to end.
func (j *jukebox) play(
	ctx, heard context.Context, playing *session, current *track,
) (over bool, err error) {
	defer playing.skip()

	err = current.chat.SendButtons(ctx,
		fmt.Sprintf("Now playing **%s**, asked for by %s.", current.title, current.byName),
		messaging.Button{Label: "Skip", Command: current.prefix + skipCommand + " " + strconv.Itoa(current.number)},
		messaging.Button{Label: "Stop", Command: current.prefix + stopCommand},
	)
	if err != nil {
		return true, fmt.Errorf("announce a track: %w", err)
	}

	err = playing.player.Play(heard, current.audio)

	switch {
	case errors.Is(err, messaging.ErrCallOver):
		return true, say(ctx, current, "Nobody is listening any more, so I left.")
	case err == nil || heard.Err() != nil:
		return false, nil
	default:
		j.log.ErrorContext(ctx, "cannot play a track", "title", current.title, "error", err)

		return false, say(ctx, current, "I couldn't play **"+current.title+"**.")
	}
}

// say writes text in the chat of about.
func say(ctx context.Context, about *track, text string) error {
	// A bot that is stopping has nothing to say.
	if about == nil || ctx.Err() != nil {
		return nil //nolint:nilerr // that is not a failure.
	}

	err := about.chat.Send(ctx, text)
	if err != nil {
		return fmt.Errorf("say what happens in the call: %w", err)
	}

	return nil
}
