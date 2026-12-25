package yunta

import (
	"context"
	"net/netip"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/module"
)

// LocalBot is Bot, which also opens links to this machine.
func LocalBot() botkit.Bot {
	bot := Bot()
	bot.Modules = []module.New{func(ctx context.Context, host module.Host) (module.Module, error) {
		return build(ctx, host, func(netip.AddrPort) bool { return true })
	}}

	return bot
}
