// Command community is the bot that helps run a Discord server or a WhatsApp
// group: it greets members, lets them pick roles, helps moderators, posts on a
// schedule and announces in several communities at once.
//
//	community [run]                      run the bot
//	community pair [--phone +<digits>]   link a WhatsApp account
//
// Its exit statuses are those of package botkit.
package main

import (
	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/internal/community"
)

func main() {
	botkit.Main(community.Bot())
}
