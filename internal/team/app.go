// Package team is a bot that tells the people of a company what they have to do:
// tasks given from the chat or by another program, and reminders on a schedule.
// A person can answer from any account they linked.
package team

import (
	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/features/identity"
	"github.com/totallynotdavid/botkit/features/posts"
	"github.com/totallynotdavid/botkit/features/tasks"
	"github.com/totallynotdavid/botkit/features/transcribe"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

// Bot describes the bot.
func Bot() botkit.Bot {
	return botkit.Bot{
		Name:      "team",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform()},
		Modules:   []module.New{tasks.New, posts.New, transcribe.New, identity.New},
		HTTP:      true,
	}
}
