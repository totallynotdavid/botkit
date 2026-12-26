// Package azumi is a bot that a group talks to by tagging it. It answers with
// Claude, and everything else it does, it does because someone asked for it in
// their own words. So it has no commands, and its operator runs it from its
// website.
package azumi

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/notion"
	"github.com/risinghq/botkit/features/sheets"
	"github.com/risinghq/botkit/features/tone"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
	"github.com/risinghq/botkit/telegram"
	"github.com/risinghq/botkit/whatsapp"
)

// Bot describes the bot.
func Bot() botkit.Bot {
	return botkit.Bot{
		Name:      "azumi",
		Platforms: []messaging.Platform{whatsapp.Platform(), discord.Platform(), telegram.Platform()},
		Modules:   []module.New{newAnswers, tone.New, notion.New, sheets.ByLink},
		Commands:  []string{},
		OwnLimits: true,
		Site:      true,
	}
}
