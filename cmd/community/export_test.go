package main

import (
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/community"
	"github.com/totallynotdavid/botkit/internal/sqlite"
)

// Command is the bot's description as the binary runs it, over a store that
// does not wait for the disk.
func Command() cli.Command {
	cmd := cli.ModuleBot(community.Bot()).Command()
	cmd.Store = []sqlite.Option{sqlite.WithoutSync()}

	return cmd
}
