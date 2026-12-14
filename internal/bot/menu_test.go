package bot_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	anywhere      = "help"
	onlyDirect    = "link"
	onlyCommunity = "kick"
)

// lister is an app with one command for each scope.
type lister struct{}

func (lister) Handle(context.Context, messaging.Message, *messaging.Chat) error { return nil }

func (lister) ListCommands() []messaging.CommandSpec {
	return []messaging.CommandSpec{
		{Name: anywhere, Scope: messaging.Anywhere},
		{Name: onlyDirect, Scope: messaging.OnlyDirect},
		{Name: onlyCommunity, Scope: messaging.OnlyCommunity},
	}
}

// menu is a service that shows commands.
type menu struct {
	*fake.Client

	offered map[string]messaging.Scope
}

func (m *menu) OfferCommands(specs []messaging.CommandSpec) {
	for _, spec := range specs {
		m.offered[spec.Name] = spec.Scope
	}
}

func TestABotOffersOnlyTheCommandsItWouldAnswer(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		groups bool
		want   map[string]messaging.Scope
	}{
		"reads groups": {true, map[string]messaging.Scope{
			anywhere: messaging.Anywhere, onlyDirect: messaging.OnlyDirect, onlyCommunity: messaging.OnlyCommunity,
		}},
		"direct only": {false, map[string]messaging.Scope{anywhere: messaging.OnlyDirect, onlyDirect: messaging.OnlyDirect}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			shown := &menu{offered: map[string]messaging.Scope{}}

			startWrapped(t, lister{}, bot.Options{Groups: test.groups}, func(client *fake.Client) messaging.Transport {
				shown.Client = client

				return shown
			})

			if !reflect.DeepEqual(shown.offered, test.want) {
				t.Errorf("offered %v, want %v", shown.offered, test.want)
			}
		})
	}
}
