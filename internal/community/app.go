// Package community is a bot that helps run a community: it greets members, lets
// them pick roles, records warnings, removes troublemakers, posts on a schedule,
// plans events, makes new groups and channels, announces in several communities at
// once, writes down voice messages and links the accounts one person has on
// several services. Each community configures it from the chat. Who may do what
// there is the service's own permissions, so the bot keeps no list of moderators.
package community

import (
	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/module/connect"
	"github.com/totallynotdavid/botkit/internal/module/events"
	"github.com/totallynotdavid/botkit/internal/module/identity"
	"github.com/totallynotdavid/botkit/internal/module/moderation"
	"github.com/totallynotdavid/botkit/internal/module/places"
	"github.com/totallynotdavid/botkit/internal/module/posts"
	"github.com/totallynotdavid/botkit/internal/module/roles"
	"github.com/totallynotdavid/botkit/internal/module/say"
	"github.com/totallynotdavid/botkit/internal/module/stickers"
	"github.com/totallynotdavid/botkit/internal/module/transcribe"
	"github.com/totallynotdavid/botkit/internal/module/welcome"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
	"github.com/totallynotdavid/botkit/messaging"
)

// Bot describes the bot.
func Bot() module.Bot {
	return module.Bot{
		Name:      "community",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform()},
		Modules: []module.New{
			roles.New, moderation.New, welcome.New, posts.New, places.New, connect.New, events.New,
			transcribe.New, stickers.New, say.New, identity.New,
		},
	}
}
