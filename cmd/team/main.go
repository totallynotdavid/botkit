// Command team is the bot that tells the people of a company what they have to
// do. A manager gives tasks from the chat, and other programs give them over
// HTTP.
//
//	team [run]                      run the bot
//	team pair [--phone +<digits>]   link a WhatsApp account
//
// Its exit statuses are those of package botkit.
package main

import (
	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/internal/team"
)

func main() {
	botkit.Main(team.Bot())
}
