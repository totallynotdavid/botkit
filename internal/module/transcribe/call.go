package transcribe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	// maxWaiting is how many utterances may wait for the transcription server.
	maxWaiting = 256
	// maxFailures is how many utterances in a row may fail before the bot leaves.
	maxFailures = 3
)

// Why the bot left a call on its own.
var (
	errBehind = errors.New("the transcription server is slower than the call")
	errDeaf   = errors.New("the transcription server keeps failing")
)

// calls are the calls the bot is in, one per community at most.
type calls struct {
	*transcribe

	log    *slog.Logger
	prefix string

	mu   sync.Mutex
	open map[messaging.Address]*call
}

// call is one call the bot writes down, in the call's own chat.
type call struct {
	*calls

	chat  *messaging.Chat
	leave context.CancelFunc
	queue chan messaging.CallSpoken
	// joined gets the outcome of joining, once.
	joined chan error

	mu sync.Mutex
	// place is the call. It is zero until the bot told the people in it.
	place messaging.Entity
	// heard are all the people who were told, also those who left since.
	heard []messaging.Address
}

func (c *calls) commands() []module.Command {
	return []module.Command{
		{
			Name: "listen", Description: "Join your call and write down what is said", Usage: "listen",
			Does: []messaging.Action{messaging.JoinCall},
			Run:  c.listen,
		},
		{
			Name: "hangup", Description: "Leave the call and stop writing", Usage: "hangup",
			Run: c.stop,
		},
	}
}

func (c *calls) listen(ctx context.Context, req module.Request) error {
	service, err := req.Calls()
	if err != nil {
		return err
	}

	joined := make(chan error, 1)

	// The call outlasts the command, which is answered once the bot is in.
	err = req.Chat.Go("write down a call", func(ctx context.Context) error {
		return c.attend(ctx, service, req, joined)
	})
	if err != nil {
		return fmt.Errorf("start listening: %w", err)
	}

	select {
	case err = <-joined:
		return err
	case <-ctx.Done():
		return fmt.Errorf("join the call: %w", ctx.Err())
	}
}

func (c *calls) stop(ctx context.Context, req module.Request) error {
	c.mu.Lock()
	current := c.open[req.Message.Community]
	c.mu.Unlock()

	if current == nil {
		return messaging.Refuse("I'm in no call here.")
	}

	if !current.hears(req.Message.User) {
		err := req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return err
		}
	}

	current.leave()

	return nil
}

// attend is in a call from joining it to its last line. joined gets the outcome
// of joining, and an error after that is returned.
func (c *calls) attend(ctx context.Context, service messaging.Calls, req module.Request, joined chan error) error {
	listening, leave := context.WithCancel(ctx)
	defer leave()

	current := &call{
		calls: c, chat: req.Chat, leave: leave, joined: joined, queue: make(chan messaging.CallSpoken, maxWaiting),
	}

	community := req.Message.Community
	if !c.claim(community, current) {
		joined <- messaging.Refuse("I'm already in a call here. Stop it with `%shangup`.", req.Prefix)

		return nil
	}
	defer c.release(community)

	written := make(chan error, 1)

	go func() { written <- current.write(ctx) }()

	err := service.Listen(listening, community, req.Message.User, func(event messaging.CallEvent) error {
		return current.handle(listening, event, req)
	})

	close(current.queue)

	err = errors.Join(<-written, err)

	if current.where().Address == "" {
		if err == nil {
			err = messaging.Refuse("The call ended before I could join it.")
		}

		joined <- err

		return nil
	}

	if ctx.Err() != nil {
		return nil
	}

	return errors.Join(err, current.say(ctx, farewell(err)))
}

func (c *calls) claim(community messaging.Address, current *call) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.open[community] != nil {
		return false
	}

	c.open[community] = current

	return true
}

func (c *calls) release(community messaging.Address) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.open, community)
}

func (c *call) handle(ctx context.Context, event messaging.CallEvent, req module.Request) error {
	switch event := event.(type) {
	case messaging.CallJoined:
		return c.welcome(ctx, event, req)
	case messaging.CallSpoken:
		select {
		case c.queue <- event:
		default:
			return errBehind
		}
	}

	return nil
}

// welcome tells people that they are written down. Nothing they say is heard
// before that, so an error here keeps the bot from listening.
func (c *call) welcome(ctx context.Context, event messaging.CallJoined, req module.Request) error {
	mentions := make([]string, 0, len(event.People))
	for _, person := range event.People {
		mentions = append(mentions, person.Mention)
	}

	err := c.chat.SendTo(ctx, event.Call.Address, fmt.Sprintf(
		"%s: I'm in this call and I write here what you say. Anyone in it can stop me with `%shangup`.",
		strings.Join(mentions, " "), c.prefix,
	))

	first := c.where().Address == ""

	if err != nil {
		if !first {
			return fmt.Errorf("tell a newcomer about the writing: %w", err)
		}

		c.log.WarnContext(ctx, "cannot write in the chat of the call", "error", err)

		return messaging.Refuse("I can't write in the chat of **%s**, so I won't listen there.", event.Call.Name)
	}

	c.remember(event)

	if !first {
		return nil
	}

	if req.Message.Chat != event.Call.Address {
		err = req.Reply(ctx, "I'm in **%s**. What is said goes to the chat of that call.", event.Call.Name)
	}

	c.joined <- err

	return nil
}

// write writes the queue down in order until it is closed. It goes on after the
// bot left the call, for what was said before, and stops when ctx is done.
func (c *call) write(ctx context.Context) error {
	failures := 0

	for spoken := range c.queue {
		if ctx.Err() != nil || failures == maxFailures {
			continue
		}

		text, err := c.speech.Transcribe(ctx, spoken.Audio, spoken.MIME)

		failures++
		if err == nil {
			failures = 0
		} else {
			c.log.WarnContext(ctx, "cannot transcribe what was said in a call", "error", err)

			text = "(I could not make this out)"
		}

		if text != "" {
			err = c.say(ctx, fmt.Sprintf("**%s**: %s", spoken.Speaker.Name, text))
			if err != nil {
				c.log.WarnContext(ctx, "cannot write down a call", "error", err)
			}
		}

		if failures == maxFailures {
			c.leave()
		}
	}

	if failures == maxFailures {
		return errDeaf
	}

	return nil
}

func (c *call) say(ctx context.Context, text string) error {
	err := c.chat.SendTo(ctx, c.where().Address, text)
	if err != nil {
		return fmt.Errorf("write in the chat of the call: %w", err)
	}

	return nil
}

func (c *call) remember(event messaging.CallJoined) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.place = event.Call

	for _, person := range event.People {
		c.heard = append(c.heard, person.Address)
	}
}

func (c *call) where() messaging.Entity {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.place
}

func (c *call) hears(user messaging.Address) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return slices.Contains(c.heard, user)
}

// farewell is the last line of a call that ended with err.
func farewell(err error) string {
	switch {
	case err == nil:
		return "I stopped writing down this call."
	case errors.Is(err, errBehind):
		return "I stopped writing down this call: you speak faster than I can write."
	case errors.Is(err, errDeaf):
		return "I stopped writing down this call: my transcription server does not answer."
	}

	return "I stopped writing down this call: something went wrong on my side."
}
