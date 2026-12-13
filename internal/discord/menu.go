package discord

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	disgobot "github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/totallynotdavid/botkit/internal/bot"
)

const (
	// maxDescription is how many characters Discord accepts in a description.
	maxDescription = 100
	menuTimeout    = 15 * time.Second
)

// OfferCommands keeps the commands that the next Connect shows as slash
// commands.
func (c *Client) OfferCommands(specs []bot.CommandSpec) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.offered = specs
}

func (s *session) offer(name string) (bot.CommandSpec, bool) {
	at := slices.IndexFunc(s.offered, func(spec bot.CommandSpec) bool { return spec.Name == name })
	if at < 0 {
		return bot.CommandSpec{}, false
	}

	return s.offered[at], true
}

// publish replaces the bot's slash commands with the offered ones. Typed
// commands work without it, so a failure does not stop the bot.
func (c *Client) publish(ctx context.Context, disgo *disgobot.Client) {
	if len(c.offered) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, menuTimeout)
	defer cancel()

	commands := make([]api.ApplicationCommandCreate, 0, len(c.offered))
	for _, spec := range c.offered {
		commands = append(commands, slashCommand(spec))
	}

	_, err := disgo.Rest.SetGlobalCommands(disgo.ApplicationID, commands, rest.WithCtx(ctx))
	if err != nil {
		c.log.Warn("could not publish the slash commands; typed commands still work", slog.Any("error", err))
	}
}

func slashCommand(spec bot.CommandSpec) api.SlashCommandCreate {
	command := api.SlashCommandCreate{Name: spec.Name, Description: description(spec.Description, spec.Name)}

	switch spec.Scope {
	case bot.OnlyDirect:
		command.Contexts = []api.InteractionContextType{api.InteractionContextTypeBotDM}
	case bot.OnlyCommunity:
		command.Contexts = []api.InteractionContextType{api.InteractionContextTypeGuild}
	case bot.Anywhere:
		command.Contexts = []api.InteractionContextType{api.InteractionContextTypeGuild, api.InteractionContextTypeBotDM}
	}

	// Discord refuses a required option after an optional one.
	params := slices.SortedStableFunc(slices.Values(spec.Params), func(a, b bot.Param) int {
		return cmp.Compare(optional(a), optional(b))
	})
	for _, param := range params {
		command.Options = append(command.Options, slashOption(param))
	}

	return command
}

func optional(param bot.Param) int {
	if param.Required {
		return 0
	}

	return 1
}

func slashOption(param bot.Param) api.ApplicationCommandOption { //nolint:ireturn // disgo has a type per kind.
	about := description(param.Description, param.Name)

	switch param.Kind {
	case bot.Member:
		return api.ApplicationCommandOptionUser{Name: param.Name, Description: about, Required: param.Required}
	case bot.Role:
		return api.ApplicationCommandOptionRole{Name: param.Name, Description: about, Required: param.Required}
	case bot.Channel:
		return api.ApplicationCommandOptionChannel{Name: param.Name, Description: about, Required: param.Required}
	case bot.Text:
	}

	text := api.ApplicationCommandOptionString{Name: param.Name, Description: about, Required: param.Required}
	for _, choice := range param.Choices {
		text.Choices = append(text.Choices, api.ApplicationCommandOptionChoiceString{Name: choice, Value: choice})
	}

	return text
}

// description cuts text to what Discord accepts. Discord also refuses an empty
// one, so a command without a description shows its name.
func description(text, name string) string {
	if text == "" {
		return name
	}

	return fmt.Sprintf("%.*s", maxDescription, text)
}
