// Package community is a bot that helps run a community: it greets members, lets
// them pick roles, records warnings, removes troublemakers, posts on a schedule
// and links the accounts one person has on several services. Each community
// configures it from the chat. Who may do what is the service's own
// permissions, so the bot keeps no list of moderators.
package community

import (
	"context"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/module/identity"
	"github.com/totallynotdavid/botkit/internal/module/moderation"
	"github.com/totallynotdavid/botkit/internal/module/posts"
	"github.com/totallynotdavid/botkit/internal/module/roles"
	"github.com/totallynotdavid/botkit/internal/module/welcome"
)

// New builds the bot, which keeps its state in the host's database.
func New(ctx context.Context, host module.Host, cfg Config) (cli.Built, error) {
	host.Prefix = cfg.Prefix

	built, err := module.Build(ctx, host,
		roles.New, moderation.New, welcome.New, posts.New, identity.New)
	if err != nil {
		return cli.Built{}, fmt.Errorf("set up the community bot: %w", err)
	}

	return built, nil
}
