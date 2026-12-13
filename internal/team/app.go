// Package team is a bot that tells the people of a company what they have to do:
// tasks given from the chat or by another program, and reminders on a schedule.
// A person can answer from any account they linked.
package team

import (
	"context"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/module/identity"
	"github.com/totallynotdavid/botkit/internal/module/posts"
	"github.com/totallynotdavid/botkit/internal/module/tasks"
)

// New builds the bot, which keeps its state in the host's database.
func New(ctx context.Context, host module.Host, cfg Config) (cli.Built, error) {
	host.Prefix = cfg.Prefix

	built, err := module.Build(ctx, host, tasks.New, posts.New, identity.New)
	if err != nil {
		return cli.Built{}, fmt.Errorf("set up the team bot: %w", err)
	}

	return built, nil
}
