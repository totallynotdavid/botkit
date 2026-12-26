// Command assistant answers whoever tags it in a group chat, with Claude.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/assistant"
	"github.com/risinghq/botkit/features/files"
	"github.com/risinghq/botkit/features/github"
	"github.com/risinghq/botkit/features/moderation"
	"github.com/risinghq/botkit/features/notion"
	"github.com/risinghq/botkit/features/polls"
	"github.com/risinghq/botkit/features/say"
	"github.com/risinghq/botkit/features/screenshots"
	"github.com/risinghq/botkit/features/sheets"
	"github.com/risinghq/botkit/features/stickers"
	"github.com/risinghq/botkit/features/tables"
	"github.com/risinghq/botkit/features/tone"
	"github.com/risinghq/botkit/features/web"
	"github.com/risinghq/botkit/features/youtube"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

func main() {
	botkit.Main(newBot())
}

func newBot() botkit.Bot {
	return botkit.Bot{
		Name:      "assistant",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
		Modules:   []module.New{assistant.New, tone.New, polls.New, say.New, stickers.New, moderation.New, web.New, screenshots.New, files.New, tables.New, youtube.New, github.New, notion.New, sheets.New},
		Site:      true,
	}
}
