package screenshots

import (
	"context"
	"net/netip"

	"github.com/risinghq/botkit/module"
)

// Near is New for pages on this machine, except those at the port forbidden.
func Near(forbidden uint16) module.New {
	return func(ctx context.Context, host module.Host) (module.Module, error) {
		return build(ctx, host, func(target netip.AddrPort) bool { return target.Port() != forbidden })
	}
}
