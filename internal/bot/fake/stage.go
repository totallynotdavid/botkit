package fake

import (
	"context"
	"fmt"
	"slices"

	"github.com/risinghq/botkit/messaging"
)

var (
	_ messaging.Players = (*Server)(nil)
	_ messaging.Player  = (*player)(nil)
)

// stage is the call in Lounge as the bot plays in it. s.mu guards it.
type stage struct {
	people []messaging.Address
	joined bool
	// playing is what Play was last given, until it ends.
	playing *playing
	// changed closes and is replaced when any of this changes.
	changed chan struct{}
}

type playing struct {
	audio []byte
	ctx   context.Context //nolint:containedctx // it says whether the Play still wants to be heard.
	done  chan struct{}
}

// stageChanged wakes whoever waits for the stage. s.mu must be held.
func (s *Server) stageChanged() {
	close(s.stage.changed)
	s.stage.changed = make(chan struct{})
}

// Gather makes people the ones in the call of Lounge.
func (s *Server) Gather(people ...messaging.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stage.people = slices.Clone(people)
	s.stageChanged()
}

// Playing is the audio the bot plays now, or nil.
func (s *Server) Playing() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stage.playing == nil {
		return nil
	}

	return s.stage.playing.audio
}

// FinishPlaying lets what the bot plays come to its end.
func (s *Server) FinishPlaying() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stage.playing != nil {
		close(s.stage.playing.done)
		s.stage.playing = nil
		s.stageChanged()
	}
}

// WaitForStage returns once the bot is out of the call or plays something it
// has not given up on.
func (s *Server) WaitForStage(ctx context.Context) error {
	for {
		s.mu.Lock()
		current := s.stage.playing
		settled := !s.stage.joined ||
			current != nil && current.ctx.Err() == nil && len(s.stage.people) > 0
		changed := s.stage.changed
		s.mu.Unlock()

		if settled {
			return nil
		}

		select {
		case <-changed:
		case <-ctx.Done():
			return fmt.Errorf("wait for the call: %w", ctx.Err())
		}
	}
}

// Enter implements messaging.Players.
func (s *Server) Enter(_ context.Context, _, user messaging.Address) (messaging.Player, error) { //nolint:ireturn // messaging.Players says so.
	s.mu.Lock()
	defer s.mu.Unlock()

	switch {
	case s.stage.joined:
		return nil, messaging.Refuse("I'm already in a call here.")
	case !slices.Contains(s.stage.people, user):
		return nil, messaging.Refuse("Join a call first, then ask me again.")
	}

	s.stage.joined = true

	return &player{server: s}, nil
}

type player struct{ server *Server }

func (*player) Where() messaging.Entity {
	return messaging.Entity{Address: Lounge, Name: "lounge", Mention: mention("#", Lounge)}
}

func (p *player) Audience(context.Context) ([]messaging.Address, error) {
	p.server.mu.Lock()
	defer p.server.mu.Unlock()

	return slices.Clone(p.server.stage.people), nil
}

func (p *player) Play(ctx context.Context, audio []byte) error {
	server := p.server
	current := &playing{audio: audio, ctx: ctx, done: make(chan struct{})}

	server.mu.Lock()
	server.stage.playing = current
	server.stageChanged()
	server.mu.Unlock()

	for {
		server.mu.Lock()
		alone := len(server.stage.people) == 0
		changed := server.stage.changed
		server.mu.Unlock()

		if alone {
			return messaging.ErrCallOver
		}

		select {
		case <-current.done:
			return nil
		case <-ctx.Done():
			return fmt.Errorf("play in the call: %w", ctx.Err())
		case <-changed:
		}
	}
}

func (p *player) Leave(context.Context) {
	p.server.mu.Lock()
	defer p.server.mu.Unlock()

	p.server.stage.joined, p.server.stage.playing = false, nil
	p.server.stageChanged()
}
