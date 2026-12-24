// Package community is a bot that helps run a community: it greets members, lets
// them pick roles, records warnings, removes troublemakers, posts on a schedule,
// plans events, makes new groups and channels, announces in several communities at
// once, writes down voice messages and links the accounts one person has on
// several services. Each community configures it from the chat. Who may do what
// there is the service's own permissions, so the bot keeps no list of moderators.
package community

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/connect"
	"github.com/risinghq/botkit/features/events"
	"github.com/risinghq/botkit/features/identity"
	"github.com/risinghq/botkit/features/moderation"
	"github.com/risinghq/botkit/features/places"
	"github.com/risinghq/botkit/features/polls"
	"github.com/risinghq/botkit/features/posts"
	"github.com/risinghq/botkit/features/roles"
	"github.com/risinghq/botkit/features/say"
	"github.com/risinghq/botkit/features/stickers"
	"github.com/risinghq/botkit/features/transcribe"
	"github.com/risinghq/botkit/features/welcome"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

// Bot describes the bot.
func Bot() botkit.Bot {
	return botkit.Bot{
		Name:      "community",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
		Modules: []module.New{
			roles.New, moderation.New, welcome.New, posts.New, places.New, connect.New, events.New,
			transcribe.New, stickers.New, say.New, polls.New, identity.New,
		},
		Site: true,
	}
}
