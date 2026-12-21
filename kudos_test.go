package botkit_test

import (
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/botkittest"
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/features/identity"
	"github.com/totallynotdavid/botkit/features/roles"
	"github.com/totallynotdavid/botkit/features/welcome"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

func kudosBot() botkit.Bot {
	return botkit.Bot{
		Name:      "thanks",
		Platforms: []messaging.Platform{discord.Platform()},
		Modules:   []module.New{newKudos, identity.New, roles.New, welcome.New},
	}
}

func TestAModuleWrittenOutsideRunsWhereverTheBotDoes(t *testing.T) {
	t.Parallel()

	places := map[string]func(testing.TB, botkit.Bot, ...botkittest.Option) *botkittest.Room{
		"server": botkittest.NewServer,
		"group":  botkittest.NewGroup,
	}
	for name, open := range places {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room := open(t, kudosBot())
			room.Write("ana", "!kudos @luis")

			thanked := room.Write("owner", "!kudos @luis")
			if thanked.Text() != "@luis now has 2 kudos." || thanked.Reaction != "✅" {
				t.Errorf("kudos answered %+v, want the second one counted", thanked)
			}

			refused := room.Write("ana", "!kudos @ana")
			if refused.Text() != "You cannot thank yourself." || refused.Reaction != "❌" {
				t.Errorf("kudos to oneself answered %+v, want a refusal", refused)
			}

			unfinished := room.Write("ana", "!kudos")
			if !strings.Contains(unfinished.Text(), "!help kudos") || unfinished.Reaction != "❌" {
				t.Errorf("kudos to nobody answered %+v, want how to use it", unfinished)
			}
		})
	}
}

func TestARoomTellsWhatItsServiceLacks(t *testing.T) {
	t.Parallel()

	server := botkittest.NewServer(t, kudosBot()).Write("owner", "!roles add @gamers")
	group := botkittest.NewGroup(t, kudosBot()).Write("owner", "!roles add @gamers")

	if server.Reaction != "✅" || group.Reaction != "❌" {
		t.Errorf("offering a role answered %+v in a server and %+v in a group, want only the server to do it", server, group)
	}
}

func TestARoomHearsNewMembersAndDirectMessages(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, kudosBot())
	room.Write("owner", "!welcome set Hi {user}!")

	greeted := room.Join("rosa")
	if greeted.Text() != "Hi @rosa!" || greeted.Messages[0].To != "general" {
		t.Errorf("rosa joined and the bot answered %+v, want a greeting in general", greeted)
	}

	linking := room.WriteDirect("rosa", "!link")
	if len(linking.Messages) == 0 || linking.Messages[0].To != "rosa" {
		t.Errorf("a direct !link answered %+v, want the code sent to rosa", linking)
	}
}
