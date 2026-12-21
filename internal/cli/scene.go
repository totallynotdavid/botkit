package cli

import (
	"strings"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	// joinCommand makes someone join the REPL's community, as in ":join rosa".
	joinCommand = ":join"
	// directCommand writes to the bot in private as someone, as in ":dm rosa hi".
	directCommand = ":dm"

	// directChat starts the address of a person's direct chat in the community's
	// scene, where a plain name is a channel.
	directChat = "@"
)

// scene is the fake service a REPL talks in.
type scene struct {
	client    *fake.Client
	transport messaging.Transport
	// chat is where the user writes.
	chat messaging.Address
	// say sends text as the user.
	say func(text string)
	// join adds a member to the community. Nil for a bot that manages none.
	join func(name string)
	// direct sends text to the bot in private as name. Nil when join is.
	direct func(name, text string)
	// hint tells the user who and what is there.
	hint string
}

// replUser is who types in the REPL of the bot cfg describes.
func replUser(cfg settings, owner bool) messaging.Address {
	switch {
	case !cfg.community:
		return cfg.links[0].platform.REPLUser
	case owner:
		return fake.Owner
	default:
		return fake.Ana
	}
}

func newScene(cfg settings, user messaging.Address) scene {
	if !cfg.community {
		client := fake.New()

		return scene{
			client:    client,
			transport: client,
			chat:      user,
			say: func(text string) {
				client.Deliver(messaging.Message{Sender: user, PushName: "REPL user", Text: text})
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
		direct: func(name, text string) {
			server.Deliver(messaging.Message{
				Sender: messaging.Address(name), Chat: messaging.Address(directChat + name), PushName: name, Text: text,
			})
		},
		hint: "You are " + string(user) + " in #general of a made-up server.\n" +
			"Members: owner, ana, luis. Channels: general, announcements, mod-log. Roles: gamers, staff.\n" +
			"Write " + fake.Tag + " in a message to tag the bot. Type " + joinCommand + " <name> to make someone join, and " +
			directCommand + " <name> <text> to write to the bot in private as them.",
	}
}

// act does what line asks: it makes someone join, writes to the bot in private,
// or says line as the user.
func (s scene) act(line string) {
	verb, rest, _ := strings.Cut(line, " ")

	switch {
	case verb == joinCommand && s.join != nil:
		s.join(strings.TrimSpace(rest))
	case verb == directCommand && s.direct != nil:
		name, text, _ := strings.Cut(strings.TrimSpace(rest), " ")
		s.direct(name, strings.TrimSpace(text))
	default:
		s.say(line)
	}
}

// label names a chat the user does not write in, as the REPL shows it.
func label(chat messaging.Address) string {
	if strings.HasPrefix(string(chat), directChat) {
		return string(chat)
	}

	return "#" + string(chat)
}
