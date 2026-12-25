package lighthouse

import (
	"context"
	"fmt"
	"strconv"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	openCommand   = "lighthouse"
	joinCommand   = "aboard"
	startCommand  = "sail"
	wreckCommand  = "wreck"
	watchCommand  = "watch"
	accuseCommand = "accuse"
	stopCommand   = "abandon"

	seatParam = "seat"
)

func (t *table) commands() []module.Command {
	seat := []messaging.Param{{Name: seatParam, Description: "Their number", Required: true}}

	return []module.Command{
		{Name: openCommand, Description: "Open a game of Lighthouse", Usage: openCommand, Run: t.open},
		{Name: joinCommand, Description: "Join the game of this chat", Usage: joinCommand, Run: t.join},
		{Name: startCommand, Description: "Start the game you opened", Usage: startCommand, Run: t.start},
		{
			Name: wreckCommand, Description: "Choose who is lost tonight", Usage: wreckCommand + " <seat>",
			Params: seat, Place: module.InDirect, Run: t.wreck,
		},
		{
			Name: watchCommand, Description: "Learn whether a player is a wrecker", Usage: watchCommand + " <seat>",
			Params: seat, Place: module.InDirect, Run: t.watch,
		},
		{Name: accuseCommand, Description: "Vote to put a player ashore", Usage: accuseCommand + " <seat>", Params: seat, Run: t.accuse},
		{Name: stopCommand, Description: "End the game of this chat", Usage: stopCommand, Run: t.abandon},
	}
}

// open sets up a game with the author in its first seat.
func (t *table) open(ctx context.Context, req module.Request) error {
	chat := req.Message.Chat

	err := t.sit(req, func() (*game, error) {
		if t.games[chat] != nil {
			return nil, messaging.Refuse("There is a game here already.")
		}

		opened := &game{
			chat: chat, community: req.Message.Community, prefix: req.Prefix,
			until: req.Message.Time.Add(lobbyLasts),
		}
		t.games[chat] = opened

		return opened, nil
	})
	if err != nil {
		return err
	}

	err = t.welcome(ctx, req)
	if err != nil {
		return err
	}

	invite := fmt.Sprintf("%s lights the lamp. %d to %d play.", req.Message.PushName, fewest, most)

	err = req.Chat.Aloud().SendButtons(ctx, invite,
		messaging.Button{Label: "Come aboard", Command: req.Prefix + joinCommand},
		messaging.Button{Label: "Set sail", Command: req.Prefix + startCommand},
	)
	if err != nil {
		return fmt.Errorf("invite players: %w", err)
	}

	return nil
}

func (t *table) join(ctx context.Context, req module.Request) error {
	var aboard int

	err := t.sit(req, func() (*game, error) {
		played := t.games[req.Message.Chat]

		switch {
		case played == nil || played.phase != lobby:
			return nil, messaging.Refuse("No game is taking players here. Open one with `%s%s`.", req.Prefix, openCommand)
		case len(played.players) == most:
			return nil, messaging.Refuse("The boat is full.")
		}

		aboard = len(played.players) + 1

		return played, nil
	})
	if err != nil {
		return err
	}

	err = t.welcome(ctx, req)
	if err != nil {
		return err
	}

	err = req.Chat.Aloud().Send(ctx, fmt.Sprintf("%s is aboard. %d so far.", req.Message.PushName, aboard))
	if err != nil {
		return fmt.Errorf("announce a player: %w", err)
	}

	return nil
}

// sit adds the author to the game that choose returns, unless they play in one.
func (t *table) sit(req module.Request, choose func() (*game, error)) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if _, _, plays := t.seated(req.Message.User); plays {
		return messaging.Refuse("You are in a game already.")
	}

	played, err := choose()
	if err != nil {
		return err
	}

	played.players = append(played.players, player{user: req.Message.User, name: req.Message.PushName, alive: true})

	return nil
}

// welcome writes to a new player in private, which the game depends on. Who
// does not take the message leaves again.
func (t *table) welcome(ctx context.Context, req module.Request) error {
	err := send(ctx, req.Chat, note{player: req.Message.User, text: "You are aboard. I write your part here."})
	if err != nil {
		t.leave(req.Message.Chat, req.Message.User)

		return err
	}

	return nil
}

func (t *table) start(ctx context.Context, req module.Request) error {
	notes, err := t.change(req, func(played *game, _ int) ([]note, error) {
		switch {
		case played.phase != lobby:
			return nil, messaging.Refuse("The game has started.")
		case played.host() != req.Message.User:
			return nil, messaging.Refuse("%s opened this game, and starts it.", played.players[0].name)
		case len(played.players) < fewest:
			return nil, messaging.Refuse("It takes %d players. Aboard now: %d.", fewest, len(played.players))
		}

		return played.deal(req.Message.Time), nil
	})
	if err != nil {
		return err
	}

	// Answers the command itself, which the notes below do not.
	err = req.Chat.Aloud().Send(ctx, "The lamp is lit. Each of you has a part, in private.")
	if err != nil {
		return fmt.Errorf("announce the start: %w", err)
	}

	return deliver(ctx, req.Chat, notes)
}

// change runs act on the game the author plays in, and drops it once over.
func (t *table) change(req module.Request, act func(played *game, seat int) ([]note, error)) ([]note, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	played, seat, plays := t.seated(req.Message.User)
	if !plays || (req.Message.Group && played.chat != req.Message.Chat) {
		return nil, messaging.Refuse("You are not in a game here.")
	}

	notes, err := act(played, seat)

	t.clear()

	return notes, err
}

// choice is the seat the author named, when they may act in this phase and it
// is taken by somebody alive.
func choice(req module.Request, played *game, seat int, when phase, may role) (int, error) {
	actor := played.at(seat)

	switch {
	case played.phase != when:
		return 0, messaging.Refuse("It is not the time for that.")
	case !actor.alive:
		return 0, messaging.Refuse("You are out of this game.")
	case when == night && actor.role != may:
		return 0, messaging.Refuse("That is not your part.")
	}

	chosen, err := strconv.Atoi(req.Arg(seatParam))
	if err != nil || !played.living(chosen) {
		return 0, messaging.Refuse("Choose the number of a player who is still in.")
	}

	return chosen, nil
}

func (t *table) wreck(ctx context.Context, req module.Request) error {
	var answer string

	notes, err := t.change(req, func(played *game, seat int) ([]note, error) {
		chosen, err := choice(req, played, seat, night, wrecker)
		if err != nil {
			return nil, err
		}

		if played.at(chosen).role == wrecker {
			return nil, messaging.Refuse("Not one of your own.")
		}

		played.picks[seat] = chosen
		answer = "You chose " + played.at(chosen).name + "."

		return played.afterNight(req.Message.Time), nil
	})
	if err != nil {
		return err
	}

	return answerThen(ctx, req, answer, notes)
}

func (t *table) watch(ctx context.Context, req module.Request) error {
	var answer string

	notes, err := t.change(req, func(played *game, seat int) ([]note, error) {
		chosen, err := choice(req, played, seat, night, lookout)
		if err != nil {
			return nil, err
		}

		if _, watched := played.picks[seat]; watched {
			return nil, messaging.Refuse("You have watched somebody tonight.")
		}

		played.picks[seat] = chosen

		answer = played.at(chosen).name + " is no wrecker."
		if played.at(chosen).role == wrecker {
			answer = played.at(chosen).name + " is a wrecker."
		}

		return played.afterNight(req.Message.Time), nil
	})
	if err != nil {
		return err
	}

	return answerThen(ctx, req, answer, notes)
}

func (t *table) accuse(ctx context.Context, req module.Request) error {
	var answer string

	notes, err := t.change(req, func(played *game, seat int) ([]note, error) {
		chosen, err := choice(req, played, seat, day, keeper)
		if err != nil {
			return nil, err
		}

		played.picks[seat] = chosen
		answer = fmt.Sprintf("%s accuses %s.", req.Message.PushName, played.at(chosen).name)

		if !played.dayOver() {
			return nil, nil
		}

		return played.dusk(req.Message.Time), nil
	})
	if err != nil {
		return err
	}

	err = req.Chat.Aloud().Send(ctx, answer)
	if err != nil {
		return fmt.Errorf("announce a vote: %w", err)
	}

	return deliver(ctx, req.Chat, notes)
}

// answerThen answers who acted in private, and then says what came of it.
func answerThen(ctx context.Context, req module.Request, answer string, notes []note) error {
	err := req.Reply(ctx, "%s", answer)
	if err != nil {
		return err
	}

	return deliver(ctx, req.Chat, notes)
}

// abandon ends a game, for who opened it or manages the chats.
func (t *table) abandon(ctx context.Context, req module.Request) error {
	t.mu.Lock()
	played := t.games[req.Message.Chat]
	isHost := played != nil && played.host() == req.Message.User
	t.mu.Unlock()

	if played == nil {
		return messaging.Refuse("There is no game here.")
	}

	if !isHost {
		err := req.Authorize(ctx, messaging.ArrangeChats, "")
		if err != nil {
			return err
		}
	}

	t.mu.Lock()
	delete(t.games, req.Message.Chat)
	t.mu.Unlock()

	err := req.Chat.Aloud().Send(ctx, "The lamp is out. The game is over.")
	if err != nil {
		return fmt.Errorf("announce the end: %w", err)
	}

	return nil
}
