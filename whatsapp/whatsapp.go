// Package whatsapp lets a bot run on WhatsApp, as a linked device of an account.
package whatsapp

import (
	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
)

// Platform is WhatsApp. It gives the bot the subcommand pair, which links the
// account.
func Platform() botkit.Platform {
	return whatsapp.Platform()
}
