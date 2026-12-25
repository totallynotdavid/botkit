package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Environment keys of a bot that answers HTTP requests.
const (
	KeyHTTPAddr     = "BOTKIT_HTTP_ADDR"
	KeyHTTPURL      = "BOTKIT_HTTP_URL"
	KeyHTTPToken    = "BOTKIT_HTTP_TOKEN"    //nolint:gosec // the name of the setting, not a token.
	KeySitePassword = "BOTKIT_SITE_PASSWORD" //nolint:gosec // the name of the setting, not a password.
)

// minSecret is the least characters of a token or a password nobody can guess.
const minSecret = 16

var (
	// ErrWeakToken is returned by Env.Err for a missing or short BOTKIT_HTTP_TOKEN
	// or BOTKIT_SITE_PASSWORD.
	ErrWeakToken = errors.New("too short to be safe")
	// ErrBadURL is returned by Env.Err for a BOTKIT_HTTP_URL that is no web address.
	ErrBadURL = errors.New("not the address of a website")
)

// HTTP is where a bot listens for requests, and what lets them in.
type HTTP struct {
	// Addr is a host and port. Empty turns the listener off.
	Addr string
	// URL is where the web reaches Addr, without a slash at the end. It is empty when
	// the operator has not said.
	URL string
	// Token is what each request to a hook carries.
	Token string
	// Password opens the website.
	Password string
}

// HTTP reads the listener's settings, for a bot with hooks, a site or both. With
// an address, each of them needs its secret, whose value stays out of the error.
func (e *Env) HTTP(hooks, site bool) HTTP {
	cfg := HTTP{Addr: e.String(KeyHTTPAddr, ""), URL: e.webAddress(KeyHTTPURL)}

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

func (e *Env) webAddress(key string) string {
	value := strings.TrimRight(e.String(key, ""), "/")
	if value == "" {
		return ""
	}

	address, err := url.Parse(value)
	if err != nil || address.Host == "" || address.RawQuery != "" || address.Scheme != "https" && address.Scheme != "http" {
		e.errs = append(e.errs, fmt.Errorf("%s: %w: want one such as https://bot.example.org", key, ErrBadURL))
	}

	return value
}
