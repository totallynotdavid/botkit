package lighthouse

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/messaging"
)

// note is something the bot says: to the chat of a game, or to one player in
// private.
type note struct {
	// player is who reads it in private, or "" for the chat of the game.
	player  messaging.Address
	chat    messaging.Address
	text    string
	buttons []messaging.Button
}

func (g *game) say(text string) note { return note{chat: g.chat, text: text} }

func (g *game) whisper(user messaging.Address, text string) note {
	return note{player: user, chat: g.chat, text: text}
}

// choices are buttons that run command on each of seats.
func (g *game) choices(command string, seats []int) []messaging.Button {
	buttons := make([]messaging.Button, 0, len(seats))
	for _, seat := range seats {
		number := strconv.Itoa(seat)
		buttons = append(buttons, messaging.Button{
			Label: number + ". " + shortened(g.at(seat).name), Command: g.prefix + command + " " + number,
		})
	}

	return buttons
}

// shortened keeps a name within a button.
func shortened(name string) string {
	const longest = 40

	runes := []rune(name)
	if len(runes) <= longest {
		return name
	}

	return string(runes[:longest])
}

func (g *game) roleNotes() []note {
	wreckers := g.names(wrecker)
	told := map[role]string{
		keeper:  "You are a keeper. Find the wreckers by day.",
		lookout: "You are the lookout. Each night you may watch one player.",
		wrecker: "You are a wrecker. The wreckers: " + wreckers + ".",
	}

	notes := make([]note, 0, len(g.players))
	for _, p := range g.players {
		notes = append(notes, g.whisper(p.user, told[p.role]))
	}

	return notes
}

func (g *game) nightNotes() []note {
	night := fmt.Sprintf("Night %d. The boats are out. Those who act at night have a message from me.", g.round)
	actors := g.seats(func(p player) bool { return p.role != keeper })
	notes := append(make([]note, 0, len(actors)+1), g.say(night))

	for _, seat := range actors {
		actor := g.at(seat)
		ask, command := "Who do you lead onto the rocks?", wreckCommand
		targets := g.seats(func(p player) bool { return p.role != wrecker })

		if actor.role == lookout {
			ask, command = "Who do you watch tonight?", watchCommand
			targets = g.seats(func(p player) bool { return p.user != actor.user })
		}

		private := g.whisper(actor.user, ask)
		private.buttons = g.choices(command, targets)
		notes = append(notes, private)
	}

	return notes
}

func (g *game) dayNote(news string) note {
	asked := g.say(news + " Talk it over, then accuse somebody.")
	asked.buttons = g.choices(accuseCommand, g.seats(func(player) bool { return true }))

	return asked
}

func (g *game) names(kind role) string {
	var names []string

	for _, p := range g.players {
		if p.role == kind {
			names = append(names, p.name)
		}
	}

	return strings.Join(names, ", ")
}

// cast says who the wreckers were, at the end.
func (g *game) cast() string { return "The wreckers were " + g.names(wrecker) + "." }

// deliver sends notes through chat, which reaches both the game and its
// players. One that fails does not keep the others from arriving.
func deliver(ctx context.Context, chat *messaging.Chat, notes []note) error {
	failures := make([]error, 0, len(notes))
	for _, each := range notes {
		failures = append(failures, send(ctx, chat, each))
	}

	return errors.Join(failures...)
}

func send(ctx context.Context, chat *messaging.Chat, said note) error {
	where := chat.In(said.chat)

	if said.player != "" {
		direct, err := chat.Direct(ctx, said.player)
		if err != nil {
			return fmt.Errorf("reach a player: %w", err)
		}

		where = direct
	}

	var err error

	if len(said.buttons) == 0 {
		err = where.Send(ctx, said.text)
	} else {
		err = where.SendButtons(ctx, said.text, said.buttons...)
	}

	if err != nil {
		return fmt.Errorf("say it: %w", err)
	}

	return nil
}
