package yunta

import (
	"context"
	"net/netip"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/module"
)

// LocalBot is Bot, which also opens links to this machine and has no YouTube.
func LocalBot() botkit.Bot { return VideoBot("") }

// VideoBot is LocalBot with the yt-dlp at path.
func VideoBot(path string) botkit.Bot {
	bot := Bot()
	bot.Modules = []module.New{func(ctx context.Context, host module.Host) (module.Module, error) {
		return build(ctx, host, outside{allowed: func(netip.AddrPort) bool { return true }, ytdlp: path})
	}}

	return bot
}
