package module

import (
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/config"
)

// ErrNoValue is wrapped by the error for a required setting that is unset.
var ErrNoValue = errors.New("needs a value")

// Env reads the settings that the operator gives a module in environment
// variables. An empty variable counts as unset. A bad value reads as the default,
// and the bot then refuses to start with an error that names every bad one, so a
// New function has nothing to check.
type Env struct {
	settings *config.Env
}

// NewEnv reads from lookup, which has the signature of os.LookupEnv.
func NewEnv(lookup func(key string) (string, bool)) *Env {
	return &Env{settings: config.New(lookup)}
}

// String reads text. A setting without a default takes "" and is optional.
func (e *Env) String(key, def string) string { return e.settings.String(key, def) }

// Required reads text that the module cannot work without, such as an API key.
func (e *Env) Required(key string) string {
	value := e.settings.String(key, "")
	if value == "" {
		e.settings.Reject(fmt.Errorf("%s %w", key, ErrNoValue))
	}

	return value
}

// Int reads a whole number no smaller than minimum.
func (e *Env) Int(key string, def, minimum int) int { return e.settings.Int(key, def, minimum) }

// Duration reads a time such as "90s" or "5m", no shorter than minimum.
func (e *Env) Duration(key string, def, minimum time.Duration) time.Duration {
	return e.settings.Duration(key, def, minimum)
}

// Bool reads true or false.
func (e *Env) Bool(key string, def bool) bool { return e.settings.Bool(key, def) }

func (e *Env) err() error {
	err := e.settings.Err()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}

	return nil
}
