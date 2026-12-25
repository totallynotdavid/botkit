package bot

import "github.com/risinghq/botkit/messaging"

// offerCommands gives the app's commands to a transport that shows them.
func (b *Bot) offerCommands() {
	lister, lists := b.app.(messaging.CommandLister)
	menu, shows := b.client.(messaging.CommandMenu)

	if !lists || !shows {
		return
	}

	menu.OfferCommands(lister.ListCommands())
}

// tellDuties gives the app's duties to a transport that asks permissions for
// them.
func (b *Bot) tellDuties() {
	lister, lists := b.app.(messaging.DutyLister)
	taker, takes := b.client.(messaging.DutyTaker)

	if !lists || !takes {
		return
	}

	taker.TakeDuties(lister.ListDuties())
}
