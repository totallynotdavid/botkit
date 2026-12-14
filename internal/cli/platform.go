package cli

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/totallynotdavid/botkit/internal/bot/hub"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
)

// Platform is a messaging service a bot can run on. The package that connects
// to a service supplies its Platform, so a binary links only the services it
// lists.
type Platform struct {
	// Name is the service's name, for messages to the operator. In lower case it
	// is what the operator writes in BOTKIT_PLATFORMS.
	Name string
	// ParseUser and ParseGroup read an address the operator typed. They refuse
	// text that could never match one the service delivers.
	ParseUser, ParseGroup func(raw string) (messaging.Address, error)
	// Owns reports whether the service made addr, so that a bot on several
	// platforms sends through the right one. It knows every address the service
	// hands out, also those an operator cannot type.
	Owns func(addr messaging.Address) bool
	// REPLUser is who types in the offline REPL of a bot that manages no
	// community.
	REPLUser messaging.Address
	// Configure reads the service's own settings from env and returns the
	// function that connects to it. It runs for every platform a bot lists, even
	// one the operator left out, so it does not require a setting that only the
	// connection needs, such as a token.
	Configure func(env *config.Env) OpenClient
	// Subcommands are the service's own tasks for the operator, such as linking
	// an account.
	Subcommands []Subcommand
}

// OpenClient returns the connection to the service. It may keep its session in
// database.
type OpenClient func(ctx context.Context, database *sql.DB, log *slog.Logger) (messaging.Transport, error)

// platforms are the services a bot lists.
type platforms []Platform

// parseUser reads a user's address on any of the platforms.
func (p platforms) parseUser(raw string) (messaging.Address, error) {
	return p.parse(func(platform Platform) (messaging.Address, error) { return platform.ParseUser(raw) })
}

// parseGroup reads a group's address on any of the platforms.
func (p platforms) parseGroup(raw string) (messaging.Address, error) {
	return p.parse(func(platform Platform) (messaging.Address, error) { return platform.ParseGroup(raw) })
}

// parseChat reads the address of a group, or of the user a direct chat is with,
// on any of the platforms.
func (p platforms) parseChat(raw string) (messaging.Address, error) {
	group, groupErr := p.parseGroup(raw)
	if groupErr == nil {
		return group, nil
	}

	user, userErr := p.parseUser(raw)
	if userErr == nil {
		return user, nil
	}

	return "", fmt.Errorf("%w; %w", groupErr, userErr)
}

// parse returns the address the first platform to accept it reads. When all
// refuse, the error holds the reason of each.
func (p platforms) parse(with func(Platform) (messaging.Address, error)) (messaging.Address, error) {
	var refused error

	for _, platform := range p {
		addr, err := with(platform)

		switch {
		case err == nil:
			return addr, nil
		case refused == nil:
			refused = err
		default:
			refused = fmt.Errorf("%w; %w", refused, err)
		}
	}

	return "", refused
}

// link is a platform the operator chose, with the function that connects to it.
type link struct {
	platform Platform
	open     OpenClient
}

// links reads which platforms the bot runs on. It also reads the settings of
// the others, so that Describe lists every setting the bot has.
func (p platforms) links(env *config.Env) []link {
	names := make([]string, len(p))
	for i, platform := range p {
		names[i] = strings.ToLower(platform.Name)
	}

	chosen := env.Choices(config.KeyPlatforms, names[:1], names)

	var links []link

	for i, platform := range p {
		open := platform.Configure(env)
		if slices.Contains(chosen, names[i]) {
			links = append(links, link{platform: platform, open: open})
		}
	}

	return links
}

// join opens every link as the one transport the bot talks through.
func join(links []link) OpenClient {
	return func(ctx context.Context, database *sql.DB, log *slog.Logger) (messaging.Transport, error) {
		opened := make([]hub.Link, 0, len(links))

		for _, link := range links {
			client, err := link.open(ctx, database, log)
			if err != nil {
				return nil, fmt.Errorf("open %s: %w", link.platform.Name, err)
			}

			opened = append(opened, hub.Link{Name: link.platform.Name, Transport: client, Owns: link.platform.Owns})
		}

		if len(opened) == 1 {
			return opened[0].Transport, nil
		}

		return hub.New(log, opened...), nil
	}
}
