// Command yunta is a bot that a group on WhatsApp, Discord or Telegram talks to by
// tagging it. It answers with Claude.
//
//	yunta [run]                      run the bot
//	yunta pair [--phone +<digits>]   link a WhatsApp account
//
// Its exit statuses are those of package botkit.
package main

import (
	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/internal/yunta"
)

func main() {
	botkit.Main(yunta.Bot())
}
