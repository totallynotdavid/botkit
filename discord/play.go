package discord

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/disgoorg/disgo/voice"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/internal/ogg"
	"github.com/risinghq/botkit/messaging"
)

// errFrames rejects audio that disgo, which sends a packet every 20 ms, would
// play at the wrong speed.
var errFrames = errors.New("discord: a call plays packets of 20 ms")

var (
	_ messaging.Players = (*Client)(nil)
	_ messaging.Player  = (*player)(nil)
)

// player is the bot in a call it plays in.
type player struct {
	seat

	mu sync.Mutex
	// bots remembers which accounts of the call are bots.
	bots map[snowflake.ID]bool
}

// Enter implements messaging.Players in Discord's voice channels.
func (c *Client) Enter(ctx context.Context, community, user messaging.Address) (messaging.Player, error) { //nolint:ireturn // messaging.Players says so.
	taken, err := c.enter(ctx, community, user, true, viewChannel(), connect(), speak())
	if err != nil {
		return nil, err
	}

	return &player{seat: taken, bots: make(map[snowflake.ID]bool)}, nil
}

func (p *player) Where() messaging.Entity { return p.entity() }

func (p *player) Audience(ctx context.Context) ([]messaging.Address, error) {
	var people []messaging.Address

	for _, user := range p.present() {
		bot, err := p.isBot(ctx, user)
		if err != nil {
			return nil, err
		}

		if !bot {
			people = append(people, address(user))
		}
	}

	return people, nil
}

func (p *player) Play(ctx context.Context, audio []byte) error {
	packets, err := ogg.Packets(audio)
	if err != nil {
		return fmt.Errorf("read the audio: %w", err)
	}

	for _, packet := range packets {
		if ogg.Length(packet) != voice.OpusFrameSizeMs*time.Millisecond {
			return errFrames
		}
	}

	over, err := p.over(ctx)
	if err != nil || over {
		return errors.Join(err, messaging.ErrCallOver)
	}

	playing := &track{packets: packets, done: make(chan struct{})}
	p.conn.SetOpusFrameProvider(playing)

	defer playing.Close()

	return p.wait(ctx, playing.done)
}

func (p *player) Leave(ctx context.Context) {
	// A connection that is gone already must not close the one after it.
	if p.connected() {
		hangUp(ctx, p.conn)
	}
}

func (p *player) isBot(ctx context.Context, user snowflake.ID) (bool, error) {
	p.mu.Lock()
	bot, known := p.bots[user]
	p.mu.Unlock()

	if known {
		return bot, nil
	}

	member, err := p.member(ctx, address(user))
	if err != nil {
		return false, err
	}

	p.mu.Lock()
	p.bots[user] = member.User.Bot
	p.mu.Unlock()

	return member.User.Bot, nil
}

// wait returns when done closes, or sooner when nobody is left to hear.
func (p *player) wait(ctx context.Context, done <-chan struct{}) error {
	look := time.NewTicker(lookInterval)
	defer look.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("play in a call: %w", ctx.Err())
		case <-done:
			return nil
		case <-look.C:
			over, err := p.over(ctx)
			if err != nil || over {
				return errors.Join(err, messaging.ErrCallOver)
			}
		}
	}
}

// over reports whether nobody hears the bot: it is out of the call, or alone.
func (p *player) over(ctx context.Context) (bool, error) {
	if !p.connected() || p.moved() {
		return true, nil
	}

	people, err := p.Audience(ctx)

	return len(people) == 0, err
}

// track hands disgo the packets of one Play.
type track struct {
	mu      sync.Mutex
	packets [][]byte
	// sent is how many were handed out.
	sent int
	// done closes when disgo asks for more after the last one.
	done     chan struct{}
	finished bool
}

// ProvideOpusFrame implements voice.OpusFrameProvider. io.EOF makes disgo send
// silence.
func (t *track) ProvideOpusFrame() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.sent < len(t.packets) {
		t.sent++

		return t.packets[t.sent-1], nil
	}

	if !t.finished {
		t.finished = true
		close(t.done)
	}

	return nil, io.EOF
}

// Close implements voice.OpusFrameProvider. Nothing more is played.
func (t *track) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.packets, t.sent = nil, 0
	t.finished = true
}
