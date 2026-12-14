package connect

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

// Network tells another module which communities are connected, and announces in
// all of them.
type Network struct {
	store *store
	log   *slog.Logger
}

// OpenNetwork reads the connections in the host's database.
func OpenNetwork(ctx context.Context, host module.Host) (*Network, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return nil, err
	}

	return &Network{store: store, log: host.Log}, nil
}

// Connected returns the communities connected to own, by the name each had when
// it connected.
func (n *Network) Connected(ctx context.Context, own messaging.Address) ([]messaging.Entity, error) {
	connected, err := n.store.connections(ctx, own)
	if err != nil {
		return nil, err
	}

	communities := make([]messaging.Entity, 0, len(connected))
	for _, each := range connected {
		communities = append(communities, messaging.Entity{Address: each.community, Name: each.name})
	}

	return communities, nil
}

// Announce posts text in the community of req, and then in each one connected to
// it. An error means it was posted nowhere: the community of req comes first, so
// a mistake that stops it reaches nobody else. missed says, for the user to read,
// which of the others did not get it and why.
func (n *Network) Announce(ctx context.Context, req module.Request, text string) (missed []string, err error) {
	own, err := side(ctx, req)
	if err != nil {
		return nil, err
	}

	connected, err := n.store.connections(ctx, own.community)
	if err != nil {
		return nil, err
	}

	err = publish(ctx, req.Chat, own.community, text)
	if err != nil {
		return nil, err
	}

	for other := range slices.Values(connected) {
		err = publish(ctx, req.Chat, other.community, fmt.Sprintf("News from %s:\n%s", own.name, text))
		if err == nil {
			continue
		}

		n.log.WarnContext(ctx, "connect: news not sent", "to", other.community, "error", err)

		missed = append(missed, fmt.Sprintf("- %s: %s", other.name, reason(err)))
	}

	return missed, nil
}

func publish(ctx context.Context, chat *messaging.Chat, community messaging.Address, text string) error {
	there, err := chat.CommunityOf(community)
	if err != nil {
		return fmt.Errorf("reach %s: %w", community, err)
	}

	channel, err := there.FindAnnouncements(ctx, community)
	if err != nil {
		return fmt.Errorf("find the announcements of %s: %w", community, err)
	}

	err = chat.Publish(ctx, channel.Address, text)
	if err != nil {
		return fmt.Errorf("announce in %s: %w", community, err)
	}

	return nil
}

// reason is what a user may read about err.
func reason(err error) string {
	refusal, ok := errors.AsType[*messaging.RefusalError](err)
	if ok {
		return refusal.Text
	}

	return "something went wrong there. Try again later."
}
