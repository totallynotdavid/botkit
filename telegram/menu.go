package telegram

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/risinghq/botkit/messaging"
)

const (
	maxCommands    = 100
	maxDescription = 256

	// startCommand is what a person sends by opening a chat with the bot.
	startCommand = "start"
	helpCommand  = "help"
)

var commandName = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// menu is the commands of the bot, by the name Telegram gives them.
type menu struct {
	specs []messaging.CommandSpec
	typed map[string]string

	// slashes turns "!add-note" at the start of code into "/add_note". In a group,
	// Telegram hides a command without a slash from a bot that is not an admin.
	slashes *strings.Replacer
}

func newMenu(specs []messaging.CommandSpec) menu {
	offered := menu{typed: map[string]string{}}

	var slashes []string

	for _, spec := range specs {
		spec.Name = strings.ReplaceAll(strings.ToLower(spec.Name), "-", "_")
		if !commandName.MatchString(spec.Name) {
			continue
		}

		offered.specs = append(offered.specs, spec)
		offered.typed[spec.Name] = spec.Typed

		if spec.Typed != "" {
			for _, after := range []string{"`", " "} {
				slashes = append(slashes, "`"+spec.Typed+after, "`/"+spec.Name+after)
			}
		}
	}

	offered.slashes = strings.NewReplacer(slashes...)

	if help, ok := offered.typed[helpCommand]; ok && offered.typed[startCommand] == "" {
		offered.typed[startCommand] = help
	}

	return offered
}

// OfferCommands sets the commands that Telegram lists after a slash. They are
// published by the next Connect.
func (c *Client) OfferCommands(specs []messaging.CommandSpec) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.offered = specs
}

// publish shows people the commands that work where they are.
func (m menu) publish(ctx context.Context, api *telegram.Bot) error {
	err := m.publishIn(ctx, api, &models.BotCommandScopeAllPrivateChats{}, messaging.OnlyCommunity)
	if err != nil {
		return err
	}

	return m.publishIn(ctx, api, &models.BotCommandScopeAllGroupChats{}, messaging.OnlyDirect)
}

func (m menu) publishIn(
	ctx context.Context, api *telegram.Bot, scope models.BotCommandScope, without messaging.Scope,
) error {
	commands := []models.BotCommand{}

	for _, spec := range m.specs {
		if spec.Scope == without || len(commands) == maxCommands {
			continue
		}

		description := spec.Description
		if description == "" {
			description = spec.Name
		}

		commands = append(commands, models.BotCommand{
			Command: spec.Name, Description: description[:offset(description, maxDescription)],
		})
	}

	_, err := retry(ctx, func() (bool, error) {
		return api.SetMyCommands(ctx, &telegram.SetMyCommandsParams{Commands: commands, Scope: scope})
	})
	if err != nil {
		return fmt.Errorf("set the commands: %w", err)
	}

	return nil
}

// translate turns "/warn@the_bot ana" into what a person types on other
// services, such as "!warn ana". Other text stays as it is.
func (m menu) translate(text, username string) string {
	slashed, ok := strings.CutPrefix(text, "/")
	if !ok {
		return text
	}

	end := strings.IndexAny(slashed, " \n")
	if end < 0 {
		end = len(slashed)
	}

	name, bot, _ := strings.Cut(slashed[:end], "@")
	if bot != "" && !strings.EqualFold(bot, username) {
		return text
	}

	typed := m.typed[strings.ToLower(name)]
	if typed == "" {
		return text
	}

	return typed + slashed[end:]
}
