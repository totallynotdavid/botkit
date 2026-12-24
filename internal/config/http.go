package config

import (
	"errors"
	"fmt"
)

// Environment keys of a bot that answers HTTP requests.
const (
	KeyHTTPAddr     = "BOTKIT_HTTP_ADDR"
	KeyHTTPToken    = "BOTKIT_HTTP_TOKEN"    //nolint:gosec // the name of the setting, not a token.
	KeySitePassword = "BOTKIT_SITE_PASSWORD" //nolint:gosec // the name of the setting, not a password.
)

// minSecret is the least characters of a token or a password nobody can guess.
const minSecret = 16

// ErrWeakToken is returned by Env.Err for a missing or short BOTKIT_HTTP_TOKEN
// or BOTKIT_SITE_PASSWORD.
var ErrWeakToken = errors.New("too short to be safe")

// HTTP is where a bot listens for requests, and what lets them in.
type HTTP struct {
	// Addr is a host and port. Empty turns the listener off.
	Addr string
	// Token is what each request to a hook carries.
	Token string
	// Password opens the website.
	Password string
}

// HTTP reads the listener's settings, for a bot with hooks, a site or both. With
// an address, each of them needs its secret, whose value stays out of the error.
func (e *Env) HTTP(hooks, site bool) HTTP {
	cfg := HTTP{Addr: e.String(KeyHTTPAddr, "")}

	if hooks {
		cfg.Token = e.secret(KeyHTTPToken, cfg.Addr != "")
	}

	if site {
		cfg.Password = e.secret(KeySitePassword, cfg.Addr != "")
	}

	return cfg
}

func (e *Env) secret(key string, isRequired bool) string {
	value := e.String(key, "")

	if isRequired && len(value) < minSecret {
		e.errs = append(e.errs, fmt.Errorf("%s: %w: it needs %d characters or more while %s is set",
			key, ErrWeakToken, minSecret, KeyHTTPAddr))
	}

	return value
}
