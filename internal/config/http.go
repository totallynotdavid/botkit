package config

import (
	"errors"
	"fmt"
)

// Environment keys of a bot that answers HTTP requests.
const (
	KeyHTTPAddr  = "BOTKIT_HTTP_ADDR"
	KeyHTTPToken = "BOTKIT_HTTP_TOKEN" //nolint:gosec // the name of the setting, not a token.
)

// minHTTPToken is the least characters of a token nobody can guess.
const minHTTPToken = 16

// ErrWeakToken is returned by Env.Err for a missing or short BOTKIT_HTTP_TOKEN.
var ErrWeakToken = errors.New("too short to be safe")

// HTTP is where a bot listens for requests, and the token each must carry.
type HTTP struct {
	// Addr is a host and port. Empty turns the listener off.
	Addr  string
	Token string
}

// HTTP reads the listener's settings. The token is required with an address,
// and its value stays out of the error.
func (e *Env) HTTP() HTTP {
	cfg := HTTP{Addr: e.String(KeyHTTPAddr, ""), Token: e.String(KeyHTTPToken, "")}

	if cfg.Addr != "" && len(cfg.Token) < minHTTPToken {
		e.errs = append(e.errs, fmt.Errorf("%s: %w: it needs %d characters or more while %s is set",
			KeyHTTPToken, ErrWeakToken, minHTTPToken, KeyHTTPAddr))
	}

	return cfg
}
