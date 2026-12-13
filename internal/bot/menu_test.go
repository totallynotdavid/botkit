package bot_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
)

const (
	anywhere      = "help"
	onlyDirect    = "link"
	onlyCommunity = "kick"
)

// lister is an app with one command for each scope.
type lister struct{}

func (lister) Handle(context.Context, bot.Message, *bot.Chat) error { return nil }

func (lister) ListCommands() []bot.CommandSpec {
	return []bot.CommandSpec{
		{Name: anywhere, Scope: bot.Anywhere},
		{Name: onlyDirect, Scope: bot.OnlyDirect},
		{Name: onlyCommunity, Scope: bot.OnlyCommunity},
	}
}

// menu is a service that shows commands.
type menu struct {
	*fake.Client

	offered map[string]bot.Scope
}

func (m *menu) OfferCommands(specs []bot.CommandSpec) {
	for _, spec := range specs {
		m.offered[spec.Name] = spec.Scope
	}
}

func TestABotOffersOnlyTheCommandsItWouldAnswer(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		groups bool
		want   map[string]bot.Scope
	}{
		"reads groups": {true, map[string]bot.Scope{
			anywhere: bot.Anywhere, onlyDirect: bot.OnlyDirect, onlyCommunity: bot.OnlyCommunity,
		}},
		"direct only": {false, map[string]bot.Scope{anywhere: bot.OnlyDirect, onlyDirect: bot.OnlyDirect}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			shown := &menu{offered: map[string]bot.Scope{}}

			startWrapped(t, lister{}, bot.Options{Groups: test.groups}, func(client *fake.Client) bot.Transport {
				shown.Client = client

				return shown
			})

			if !reflect.DeepEqual(shown.offered, test.want) {
				t.Errorf("offered %v, want %v", shown.offered, test.want)
			}
		})
	}
}
