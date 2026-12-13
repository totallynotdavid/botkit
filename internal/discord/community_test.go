package discord_test

import (
	"errors"
	"strings"
	"testing"

	api "github.com/disgoorg/disgo/discord"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// refusal checks that err says no with text. An empty text wants no error.
func refusal(t *testing.T, err error, text string) {
	t.Helper()

	if text == "" {
		if err != nil {
			t.Errorf("error = %v, want none", err)
		}

		return
	}

	said, ok := errors.AsType[*bot.RefusalError](err)
	if !ok || !strings.Contains(said.Text, text) {
		t.Errorf("error = %v, want a refusal with %q", err, text)
	}
}

func TestPermissionsAndRanksDecideWhoMayDoWhat(t *testing.T) {
	t.Parallel()

	client, _ := serve(t).connect(t)

	tests := map[string]struct {
		actor  bot.Address
		action bot.Action
		target bot.Address
		says   string
	}{
		"a moderator configures":              {mod, bot.ManageCommunity, "", ""},
		"the owner needs no role":             {owner, bot.ManageCommunity, "", ""},
		"an administrator configures":         {chief, bot.ManageCommunity, "", ""},
		"a member configures":                 {plain, bot.ManageCommunity, "", "Manage Server"},
		"a moderator kicks a member":          {mod, bot.KickMember, plain, ""},
		"a junior kicks a member":             {junior, bot.KickMember, plain, ""},
		"a junior times a member out":         {junior, bot.TimeOutMember, plain, "Timeout Members"},
		"a junior kicks a moderator":          {junior, bot.KickMember, mod, "not below yours"},
		"a moderator kicks an equal":          {mod, bot.KickMember, mod, "not below yours"},
		"a moderator kicks the owner":         {mod, bot.KickMember, owner, "not below yours"},
		"the owner kicks above the bot":       {owner, bot.KickMember, mod, "not below mine"},
		"the owner warns above the bot":       {owner, bot.WarnMember, mod, ""},
		"an administrator cannot be silenced": {mod, bot.TimeOutMember, helper, "administrator"},
		"someone who left":                    {mod, bot.KickMember, "77", "no longer here"},
		"a role below":                        {mod, bot.GrantRole, roleGamers, ""},
		"a role as high as theirs":            {mod, bot.GrantRole, roleMod, "not below yours"},
		"a role as high as the bot's":         {owner, bot.GrantRole, roleBot, "not below mine"},
		"a role of an integration":            {owner, bot.GrantRole, roleManaged, "doesn't let anyone"},
		"the role everyone has":               {owner, bot.GrantRole, guildID, "doesn't let anyone"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			refusal(t, client.Authorize(t.Context(), guildID, test.actor, test.action, test.target), test.says)
		})
	}
}

func TestTheBotNeedsThePermissionsItUses(t *testing.T) {
	t.Parallel()

	service := serve(t)
	service.botPermissions = api.PermissionsNone
	client, _ := service.connect(t)

	refusal(t, client.Authorize(t.Context(), guildID, mod, bot.KickMember, plain), "I need the Kick Members")
	refusal(t, client.Authorize(t.Context(), guildID, mod, bot.WarnMember, plain), "")
}

func TestThingsAreFoundByMentionIDOrName(t *testing.T) {
	t.Parallel()

	client, _ := serve(t).connect(t)

	members := func(ref string) (bot.Entity, error) { return client.FindMember(t.Context(), guildID, ref) }
	roles := func(ref string) (bot.Entity, error) { return client.FindRole(t.Context(), guildID, ref) }
	channels := func(ref string) (bot.Entity, error) { return client.FindChannel(t.Context(), guildID, ref) }

	tests := map[string]struct {
		find func(ref string) (bot.Entity, error)
		ref  string
		want bot.Address
		says string
	}{
		"a mentioned member":           {members, "<@3>", plain, ""},
		"a member by nickname mention": {members, "<@!3>", plain, ""},
		"a member by ID":               {members, "3", plain, ""},
		"a member who left":            {members, "<@77>", "", "can't find the member"},
		"a role where a member goes":   {members, "<@&300>", "", "can't find the member"},
		"a mentioned role":             {roles, "<@&300>", roleGamers, ""},
		"a role by name":               {roles, "gamers", roleGamers, ""},
		"everyone is not a role":       {roles, "@everyone", "", "can't find the role"},
		"a mentioned channel":          {channels, "<#200>", lobbyID, ""},
		"a channel by name":            {channels, "#general", lobbyID, ""},
		"a name two channels share":    {channels, "twin", "", "more than one channel"},
		"a voice channel":              {channels, "voice", "", "can't find the channel"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := test.find(test.ref)
			refusal(t, err, test.says)

			if got.Address != test.want {
				t.Errorf("found %+v, want %q", got, test.want)
			}
		})
	}
}
