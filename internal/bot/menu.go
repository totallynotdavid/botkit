package bot

import "github.com/totallynotdavid/botkit/messaging"

// offerCommands gives the app's commands to a transport that shows them. A bot
// that does not read groups offers its commands only in direct chats.
func (b *Bot) offerCommands() {
	lister, lists := b.app.(messaging.CommandLister)
	menu, shows := b.client.(messaging.CommandMenu)

	if !lists || !shows {
		return
	}

	var offered []messaging.CommandSpec

	for _, spec := range lister.ListCommands() {
		if !b.opts.Groups {
			if spec.Scope == messaging.OnlyCommunity {
				continue
			}

			spec.Scope = messaging.OnlyDirect
		}

		offered = append(offered, spec)
	}

	menu.OfferCommands(offered)
}
