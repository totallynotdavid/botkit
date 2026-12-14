package bot

import "github.com/totallynotdavid/botkit/messaging"

// offerCommands gives the app's commands to a transport that shows them.
func (b *Bot) offerCommands() {
	lister, lists := b.app.(messaging.CommandLister)
	menu, shows := b.client.(messaging.CommandMenu)

	if !lists || !shows {
		return
	}

	menu.OfferCommands(lister.ListCommands())
}
