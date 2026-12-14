package posts

import (
	"context"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/module"
)

// Clock tells another module the timezone of each community, which its admins
// set with the timezone command.
type Clock struct {
	store *store
}

// OpenClock reads the timezones in the host's database.
func OpenClock(ctx context.Context, host module.Host) (*Clock, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return nil, err
	}

	return &Clock{store: store}, nil
}

// Zone refuses when community has set no timezone.
func (c *Clock) Zone(ctx context.Context, community bot.Address, prefix string) (*time.Location, error) {
	zone, set, err := c.store.chosenZone(ctx, community)
	if err != nil {
		return nil, err
	}

	if !set {
		return nil, bot.Refuse("I don't know your timezone yet. Set it first, as in `%stimezone America/Lima`.", prefix)
	}

	return zone, nil
}
