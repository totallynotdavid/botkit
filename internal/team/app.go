// Package team is a bot that tells the people of a company what they have to do:
// tasks given from the chat or by another program, and reminders on a schedule.
// A person can answer from any account they linked.
package team

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/identity"
	"github.com/risinghq/botkit/features/posts"
	"github.com/risinghq/botkit/features/tasks"
	"github.com/risinghq/botkit/features/transcribe"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

// Bot describes the bot.
func Bot() botkit.Bot {
	return botkit.Bot{
		Name:      "team",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
		Modules:   []module.New{tasks.New, posts.New, transcribe.New, identity.New},
		HTTP:      true,
	}
}
