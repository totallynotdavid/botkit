package web

import (
	"context"
	"net/netip"

	"github.com/risinghq/botkit/module"
)

const (
	MaxText      = maxText
	Unreachable  = unreachable
	Unsure       = unsure
	RefreshEvery = refreshEvery
	KeptFor      = keptFor
)

// Near is New with the servers of site, which may be on this machine.
func Near(site string) module.New {
	return func(ctx context.Context, host module.Host) (module.Module, error) {
		return build(ctx, host, func(netip.AddrPort) bool { return true }, site+"/wikipedia/%s", site+"/serper")
	}
}

func IsPublic(target netip.AddrPort) bool { return isPublic(target) }
