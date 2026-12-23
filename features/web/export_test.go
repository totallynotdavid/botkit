package web

import (
	"net/netip"

	"github.com/risinghq/botkit/module"
)

const (
	MaxText     = maxText
	Unreachable = unreachable
)

func Reading(allowed func(netip.AddrPort) bool) module.Module { return reading(allowed) }

func IsPublic(target netip.AddrPort) bool { return isPublic(target) }
