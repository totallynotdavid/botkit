package botkittest

import "time"

// Option changes how a Room starts.
type Option func(*options)

type options struct {
	vars  map[string]string
	start time.Time
}

// Setting gives the bot a setting, as the operator does in the environment. A
// room reads nothing from the environment of the machine.
func Setting(key, value string) Option {
	return func(o *options) { o.vars[key] = value }
}

// StartingAt sets the clock of the room. Without it, the room starts at the
// time of the machine.
func StartingAt(start time.Time) Option {
	return func(o *options) { o.start = start }
}
