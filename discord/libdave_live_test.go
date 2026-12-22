//go:build live && libdave

package discord_test

import (
	"github.com/disgoorg/godave"
	"github.com/disgoorg/godave/golibdave"
)

// theirDave encrypts the speakers' side of the call with Discord's own library,
// which the apps of real people use.
func theirDave() (godave.SessionCreateFunc, error) { return golibdave.NewSession, nil }
