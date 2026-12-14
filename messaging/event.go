package messaging

import "fmt"

// Event is something a Transport reports to the runtime. The set is closed:
// MessageReceived, MemberJoined, Connected, Disconnected and SessionEnded.
type Event interface {
	event()
}

type MessageReceived struct {
	Message Message
}

// MemberJoined reports that a person joined a community. Transports do not
// report bots. They may report one person more than once, for example when a
// WhatsApp invite adds them to a community and to a group of it.
type MemberJoined struct {
	Community Address
	// Lobby is where the service itself announces members, or "" when there is
	// no such place or a message there would notify everyone.
	Lobby Address
	User  Address
	Name  string
	// Mention is the text that links to the member inside a message.
	Mention string
}

// Connected reports that the session is authenticated and receiving.
type Connected struct{}

// Disconnected reports a dropped connection that the Transport retries on its
// own.
type Disconnected struct{}

// SessionEnded reports that the session is gone and will not come back without
// the operator.
type SessionEnded struct {
	Reason SessionEndReason
	// Detail is the service's reason code or ban expiry, for the operator.
	Detail string
	// Remedy tells the operator what to do. Only the Transport knows it, because
	// each service links, bans and replaces accounts in its own way.
	Remedy string
}

func (MessageReceived) event() {}
func (MemberJoined) event()    {}
func (Connected) event()       {}
func (Disconnected) event()    {}
func (SessionEnded) event()    {}

// SessionEndReason says why a session ended.
type SessionEndReason int

const (
	// NotPaired means the bot has no account to connect with.
	NotPaired SessionEndReason = iota + 1
	// LoggedOut means the service no longer accepts the bot's credentials.
	LoggedOut
	// Replaced means another process connected with the same credentials.
	Replaced
	// Banned means the service temporarily banned the account.
	Banned
	// Outdated means the service rejected the client version.
	Outdated
	// Refused means the service rejected the connection for another reason and
	// the client will not retry.
	Refused
)

func (r SessionEndReason) String() string {
	switch r {
	case NotPaired:
		return "not_paired"
	case LoggedOut:
		return "logged_out"
	case Replaced:
		return "replaced"
	case Banned:
		return "banned"
	case Outdated:
		return "outdated"
	case Refused:
		return "refused"
	default:
		return fmt.Sprintf("SessionEndReason(%d)", int(r))
	}
}

// SessionEndedError is returned when work stops because the session ended. Its
// fields are those of the SessionEnded event.
type SessionEndedError struct {
	Reason SessionEndReason
	Detail string
	Remedy string
}

func (e *SessionEndedError) Error() string {
	if e.Detail == "" {
		return "session ended: " + e.Reason.String()
	}

	return fmt.Sprintf("session ended: %s (%s)", e.Reason, e.Detail)
}
