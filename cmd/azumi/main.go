// Command azumi is a bot that a group on WhatsApp, Discord or Telegram talks to by
// tagging it. It answers with Claude.
//
//	azumi [run]                      run the bot
//	azumi pair [--phone +<digits>]   link a WhatsApp account
//
// Its exit statuses are those of package botkit.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/internal/azumi"
)

func main() {
	botkit.Main(azumi.Bot())
}
