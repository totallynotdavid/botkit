// Package tickets is the module that gives a member a private chat with the
// people who run the community, and keeps what was said there.
package tickets

import (
	"context"
	"log/slog"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	name         = "tickets"
	openCommand  = "ticket"
	closeCommand = "close"
	claimCommand = "claim"
)

type desk struct {
	store store
	log   *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	opened, err := openStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &desk{store: opened, log: host.Log}

	return module.Module{
		Name:     name,
		About:    "Gives a member a private channel with the staff.",
		Commands: feature.commands(),
		Overhear: feature.overhear,
		OnMove:   opened.move,
		OnDelete: opened.forget,
	}, nil
}

// overhear keeps what is written in a ticket, for its transcript.
func (d *desk) overhear(ctx context.Context, msg messaging.Overheard) error {
	open, found, err := d.store.ticketIn(ctx, msg.Chat)
	if err != nil || !found {
		return err
	}

	text := msg.Text
	if msg.Media != nil {
		text = "[attachment] " + text
	}

	return d.store.addLine(ctx, open.id, line{name: msg.PushName, text: text, at: msg.Time})
}
