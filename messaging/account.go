package messaging

// Account is the bot on one service, for its operator to see.
type Account struct {
	// Service is what people call it, such as "Discord".
	Service string `json:"service"`
	// Name is how people see the bot there, and Handle is how they find it: a
	// username or a phone number. Both are empty until the bot has connected once.
	Name   string `json:"name,omitempty"`
	Handle string `json:"handle,omitempty"`
	// Connected is false while the service is out of reach. The bot tries again on
	// its own, unless there is a Remedy.
	Connected bool `json:"connected"`
	// Remedy is what the operator has to do before the bot can connect, or empty.
	Remedy string `json:"remedy,omitempty"`
}

// Identified is an optional Transport interface that reports the bot's own
// accounts: one, or that of each service of a Joined transport.
type Identified interface {
	Accounts() []Account
}

// Accounts returns those of transport, or none when it does not report them.
func Accounts(transport Transport) []Account {
	identified, ok := transport.(Identified)
	if !ok {
		return nil
	}

	return identified.Accounts()
}
