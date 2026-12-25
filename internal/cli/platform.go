package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/risinghq/botkit/internal/bot/hub"
	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/messaging"
)

var errNoPlatforms = errors.New("the bot lists no Platforms")

// link is a platform the operator chose, with the function that connects to it.
type link struct {
	platform messaging.Platform
	open     messaging.OpenClient
}

// links reads which platforms the bot runs on. It also reads the settings of
// the others, so that Describe lists every setting the bot has.
func links(all messaging.Platforms, env *config.Env) []link {
	names := make([]string, len(all))
	for i, platform := range all {
		names[i] = strings.ToLower(platform.Name)
	}

	if len(all) == 0 {
		env.Reject(errNoPlatforms)
	}

	chosen := env.Choices(config.KeyPlatforms, names[:min(1, len(names))], names)

	var links []link

	for index, platform := range all {
		open, err := platform.Configure(env.String)
		if err != nil {
			env.Reject(err)
		}

		if slices.Contains(chosen, names[index]) {
			links = append(links, link{platform: platform, open: open})
		}
	}

	return links
}

// join opens every link as the one transport the bot talks through.
func join(links []link) messaging.OpenClient {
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
