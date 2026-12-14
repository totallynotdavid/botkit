// Package team is a bot that tells the people of a company what they have to do:
// tasks given from the chat or by another program, and reminders on a schedule.
// A person can answer from any account they linked.
package team

import (
	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/module/identity"
	"github.com/totallynotdavid/botkit/internal/module/posts"
	"github.com/totallynotdavid/botkit/internal/module/tasks"
	"github.com/totallynotdavid/botkit/internal/module/transcribe"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
	"github.com/totallynotdavid/botkit/messaging"
)

// Bot describes the bot.
func Bot() module.Bot {
	return module.Bot{
		Name:      "team",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform()},
		Modules:   []module.New{tasks.New, posts.New, transcribe.New, identity.New},
		HTTP:      true,
	}
}
