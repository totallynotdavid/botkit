package messaging

// Limits are the largest things that a service takes.
type Limits struct {
	// File is the size in bytes of a File.
	File int
	// PollOptions is how many options a poll has. PollQuestion and PollOption are
	// lengths in characters.
	PollOptions, PollQuestion, PollOption int
}

// Limited is an optional Transport interface for a service that takes more than
// SmallestLimits.
type Limited interface {
	Limits() Limits
}

// SmallestLimits are the ones that every service takes.
func SmallestLimits() Limits {
	return Limits{File: 10 << 20, PollOptions: 10, PollQuestion: 255, PollOption: 55} //nolint:mnd // The fields name them.
}

// LimitsOf are those of the service of address.
func LimitsOf(client Transport, address Address) (Limits, error) {
	service, err := ServiceFor(client, address)
	if err != nil {
		return Limits{}, err
	}

	if limited, ok := service.(Limited); ok {
		return limited.Limits(), nil
	}

	return SmallestLimits(), nil
}
