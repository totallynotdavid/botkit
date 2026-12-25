package messaging

// Duties are what a bot does in communities, for a service that gives each bot
// permissions of its own.
type Duties struct {
	// InCommunities is set when the bot reads and answers there, and is not only
	// for direct chats.
	InCommunities bool
	// Does are the actions the bot itself carries out there, such as KickMember.
	Does []Action
}

// DutyLister is an optional App interface for a bot that knows its Duties.
type DutyLister interface {
	ListDuties() Duties
}

// DutyTaker is an optional Transport interface for a service where a bot asks
// for its permissions. The runtime calls TakeDuties before Connect.
type DutyTaker interface {
	TakeDuties(duties Duties)
}
