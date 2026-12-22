//go:build live && !libdave

package discord_test

import (
	"errors"

	"github.com/disgoorg/godave"
)

var errNoLibdave = errors.New("the speakers need Discord's libdave: run `mise run test:call`, which downloads it")

func theirDave() (godave.SessionCreateFunc, error) { return nil, errNoLibdave }
