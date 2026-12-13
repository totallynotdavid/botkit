package cli

import (
	"strings"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
)

// joinCommand makes someone join the REPL's community, as in ":join rosa".
const joinCommand = ":join"

// scene is the fake service a REPL talks in.
type scene struct {
	client    *fake.Client
	transport bot.Transport
	// chat is where the user writes.
	chat bot.Address
	// say sends text as the user.
	say func(text string)
	// join adds a member to the community. Nil for a bot that manages none.
	join func(name string)
	// hint tells the user who and what is there.
	hint string
}

// replUser is who types in the REPL of the bot cfg describes.
func replUser(cfg settings, owner bool) bot.Address {
	switch {
	case !cfg.community:
		return cfg.links[0].platform.REPLUser
	case owner:
		return fake.Owner
	default:
		return fake.Ana
	}
}

func newScene(cfg settings, user bot.Address) scene {
	if !cfg.community {
		client := fake.New()

		return scene{
			client:    client,
			transport: client,
			chat:      user,
			say: func(text string) {
				client.Deliver(bot.Message{Sender: user, PushName: "REPL user", Text: text})
			},
		}
	}

	server := fake.NewServer()

	return scene{
		client:    server.Client,
		transport: server,
		chat:      fake.General,
		say:       func(text string) { server.Post(user, fake.General, text) },
		join:      server.Join,
		hint: "You are " + string(user) + " in #general of a made-up server.\n" +
			"Members: owner, ana, luis. Channels: general, announcements, mod-log. Roles: gamers, staff.\n" +
			"Type " + joinCommand + " <name> to make someone join.",
	}
}

// act does what line asks: it makes someone join, or says line as the user.
func (s scene) act(line string) {
	name, joining := strings.CutPrefix(line, joinCommand+" ")
	if joining && s.join != nil {
		s.join(strings.TrimSpace(name))

		return
	}

	s.say(line)
}
