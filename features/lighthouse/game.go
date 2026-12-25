package lighthouse

import (
	"math/rand/v2"
	"slices"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// The bounds of a game. A day has one button per player, so most is what a
// message can hold.
const (
	fewest = 4
	most   = 10
	// keepersPerWrecker sets how many wreckers a game has: one for every four
	// players, counting one more than there are.
	keepersPerWrecker = 4
)

const (
	lobbyLasts = 15 * time.Minute
	nightLasts = 2 * time.Minute
	dayLasts   = 5 * time.Minute
)

type role int

const (
	keeper role = iota
	lookout
	wrecker
)

type phase int

const (
	lobby phase = iota
	night
	day
	over
)

type player struct {
	user  messaging.Address
	name  string
	role  role
	alive bool
}

// game is one game in one chat. Its methods change it and return what the bot
// then says. They send nothing, so the table can hold its lock across them.
type game struct {
	chat, community messaging.Address
	prefix          string
	// players keeps the order of arrival. A player's seat is their place in it,
	// from 1.
	players []player
	phase   phase
	round   int
	// picks maps the seat of who acts to the seat they chose, in this phase.
	picks map[int]int
	until time.Time
}

func (g *game) host() messaging.Address { return g.players[0].user }

func (g *game) seat(user messaging.Address) (int, bool) {
	at := slices.IndexFunc(g.players, func(p player) bool { return p.user == user })

	return at + 1, at >= 0
}

func (g *game) at(seat int) *player { return &g.players[seat-1] }

func (g *game) living(seat int) bool {
	return seat >= 1 && seat <= len(g.players) && g.at(seat).alive
}

// seats are the living players that keep accepts.
func (g *game) seats(keep func(player) bool) []int {
	var seats []int

	for i, p := range g.players {
		if p.alive && keep(p) {
			seats = append(seats, i+1)
		}
	}

	return seats
}

// deal gives out the roles at random and starts the first night.
func (g *game) deal(now time.Time) []note {
	order := rand.Perm(len(g.players)) //nolint:gosec // it deals a game, not a secret worth guessing.
	wreckers := max(1, (len(g.players)+1)/keepersPerWrecker)

	for dealt, place := range order {
		switch {
		case dealt < wreckers:
			g.players[place].role = wrecker
		case dealt == wreckers:
			g.players[place].role = lookout
		default:
			g.players[place].role = keeper
		}
	}

	return append(g.roleNotes(), g.fall(now)...)
}

// fall starts a night.
func (g *game) fall(now time.Time) []note {
	g.phase, g.picks, g.until = night, map[int]int{}, now.Add(nightLasts)
	g.round++

	return g.nightNotes()
}

// nightOver reports whether everyone who acts at night has.
func (g *game) nightOver() bool {
	for _, seat := range g.seats(func(p player) bool { return p.role != keeper }) {
		if _, picked := g.picks[seat]; !picked {
			return false
		}
	}

	return true
}

// afterNight ends the night once nobody is left to act in it.
func (g *game) afterNight(now time.Time) []note {
	if !g.nightOver() {
		return nil
	}

	return g.dawn(now)
}

// mostPicked is the seat that most of the voters chose, the lowest of those
// that tie, with how many share the lead. It is 0 when nobody chose.
func (g *game) mostPicked(voters []int) (seat, leaders int) {
	votes := map[int]int{}

	for _, voter := range voters {
		if chosen, picked := g.picks[voter]; picked {
			votes[chosen]++
		}
	}

	best := 0

	for candidate := 1; candidate <= len(g.players); candidate++ {
		switch {
		case votes[candidate] > best:
			seat, leaders, best = candidate, 1, votes[candidate]
		case votes[candidate] == best && best > 0:
			leaders++
		}
	}

	return seat, leaders
}

// dawn ends a night: the wreckers' choice is lost, and the day starts unless
// that ends the game.
func (g *game) dawn(now time.Time) []note {
	victim, _ := g.mostPicked(g.seats(func(p player) bool { return p.role == wrecker }))

	news := "Morning. Nobody was lost in the night."

	if victim != 0 {
		g.at(victim).alive = false
		news = "Morning. " + g.at(victim).name + " did not come back from the rocks."
	}

	if end, ended := g.verdict(); ended {
		return []note{g.say(news + " " + end)}
	}

	g.phase, g.picks, g.until = day, map[int]int{}, now.Add(dayLasts)

	return []note{g.dayNote(news)}
}

// dayOver reports whether every living player has voted.
func (g *game) dayOver() bool {
	return len(g.picks) >= len(g.seats(func(player) bool { return true }))
}

// dusk ends a day: the player with the most accusations goes ashore, and the
// night falls unless that ends the game.
func (g *game) dusk(now time.Time) []note {
	accused, leaders := g.mostPicked(g.seats(func(player) bool { return true }))

	news := "The harbour could not agree, so nobody goes ashore."

	if leaders == 1 {
		sent := g.at(accused)
		sent.alive = false
		news = sent.name + " is put ashore, and was not a wrecker."

		if sent.role == wrecker {
			news = sent.name + " is put ashore. A wrecker!"
		}
	}

	if end, ended := g.verdict(); ended {
		return []note{g.say(news + " " + end)}
	}

	return append([]note{g.say(news)}, g.fall(now)...)
}

// verdict ends the game once a side has won.
func (g *game) verdict() (string, bool) {
	wreckers := len(g.seats(func(p player) bool { return p.role == wrecker }))
	others := len(g.seats(func(p player) bool { return p.role != wrecker }))

	switch {
	case wreckers == 0:
		g.phase = over

		return "The light holds: the keepers win. " + g.cast(), true
	case wreckers >= others:
		g.phase = over

		return "The light goes out: the wreckers win. " + g.cast(), true
	default:
		return "", false
	}
}

// expire ends the phase whose time is up.
func (g *game) expire(now time.Time) []note {
	if now.Before(g.until) {
		return nil
	}

	switch g.phase {
	case lobby:
		g.phase = over

		return []note{g.say("Not enough boats came in time. The game is off.")}
	case night:
		return g.dawn(now)
	case day:
		return g.dusk(now)
	case over:
	}

	return nil
}
