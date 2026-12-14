// Package community is a bot that helps run a community: it greets members, lets
// them pick roles, records warnings, removes troublemakers, posts on a schedule,
// plans events, makes new groups and channels, announces in several communities at
// once, writes down voice messages and links the accounts one person has on
// several services. Each community configures it from the chat. Who may do what
// there is the service's own permissions, so the bot keeps no list of moderators.
package community

import (
	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/features/connect"
	"github.com/totallynotdavid/botkit/features/events"
	"github.com/totallynotdavid/botkit/features/identity"
	"github.com/totallynotdavid/botkit/features/moderation"
	"github.com/totallynotdavid/botkit/features/places"
	"github.com/totallynotdavid/botkit/features/posts"
	"github.com/totallynotdavid/botkit/features/roles"
	"github.com/totallynotdavid/botkit/features/say"
	"github.com/totallynotdavid/botkit/features/stickers"
	"github.com/totallynotdavid/botkit/features/transcribe"
	"github.com/totallynotdavid/botkit/features/welcome"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

// Bot describes the bot.
func Bot() botkit.Bot {
	return botkit.Bot{
		Name:      "community",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform()},
		Modules: []module.New{
			roles.New, moderation.New, welcome.New, posts.New, places.New, connect.New, events.New,
			transcribe.New, stickers.New, say.New, identity.New,
		},
	}
}
