// Package botkit runs chat bots that are written once and work on several
// messaging services. A bot is a list of modules, and a module is one feature.
//
//	func main() {
//		botkit.Main(botkit.Bot{
//			Name:      "greeter",
//			Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
//			Modules:   []module.New{hello, identity.New},
//		})
//	}
//
// Package module is what a feature such as hello is written with, the packages
// under features are ready to use, discord, whatsapp and telegram are the
// services, and messaging is what a bot and a service say to each other.
package botkit

import (
	"github.com/risinghq/botkit/internal/cli"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// Bot describes a bot made of modules.
type Bot struct {
	// Name is the binary's name, which its messages start with.
	Name string
	// Platforms are the services the bot can run on, at least one. The operator
	// picks among them with BOTKIT_PLATFORMS; the first is the default.
	Platforms []messaging.Platform
	// Modules are its features. Help lists their commands in this order.
	Modules []module.New
	// Prefix starts a command, unless the operator sets BOTKIT_PREFIX. Empty means
	// "!".
	Prefix string
	// Commands are the names of the commands that people can type. Nil is all
	// commands of the modules, and the help. A bot that people only talk to names
	// few, or has an empty list.
	Commands []string
	// OwnLimits is set for a bot whose modules limit how much each person may ask.
	// The bot then has no limit of its own, and BOTKIT_RATE_LIMIT_* do nothing.
	OwnLimits bool
	// HTTP lets other programs reach the modules' hooks, once the operator sets
	// BOTKIT_HTTP_ADDR.
	HTTP bool
	// Site gives the bot a website, where its operator switches the modules off and
	// on and sees what they keep. It opens once the operator sets BOTKIT_HTTP_ADDR.
	Site bool
}

// Main runs the command line of b and exits. The exit status is 0 after SIGINT
// or SIGTERM, 78 when the bot's session ended and needs the operator, 1 for any
// other failure and 2 for bad usage.
func Main(b Bot) {
	cli.Main(cli.ModuleBot(b).Command())
}
