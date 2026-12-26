package connect

import (
	"context"
	"fmt"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// connectFeed makes a public feed, such as a WhatsApp channel, an outlet of the
// community. It needs no confirmation: a feed has no members who could agree,
// and Request.Broadcast says who may use one.
func (c *connect) connectFeed(ctx context.Context, req module.Request) error {
	feed, err := req.Broadcast(ctx, req.Args)
	if err != nil {
		return fmt.Errorf("connect a feed: %w", err)
	}

	name := module.Preview(feed.Mention)

	err = c.store.saveFeed(ctx, req.Message.Community, messaging.Entity{Address: feed.Address, Name: name})
	if err != nil {
		return err
	}

	c.log.InfoContext(ctx, "feed_connected",
		"community", req.Message.Community, "feed", feed.Address, "by", req.Message.User)

	return req.Reply(ctx, "From now on, `%sannounce <text>` also posts in %s. "+
		"`%sconnections` shows how to undo it.", req.Prefix, name, req.Prefix)
}

func (c *connect) disconnectFeed(ctx context.Context, req module.Request, feed messaging.Entity) error {
	err := c.store.removeFeed(ctx, req.Message.Community, feed.Address)
	if err != nil {
		return err
	}

	c.log.InfoContext(ctx, "feed_disconnected",
		"community", req.Message.Community, "feed", feed.Address, "by", req.Message.User)

	return req.Reply(ctx, "`%sannounce` no longer posts in %s.", req.Prefix, feed.Name)
}

// announceInFeeds posts text in the feeds of the community of req. The text
// carries no name, because a feed speaks for the community. missed is as in
// Network.Announce.
func (c *connect) announceInFeeds(ctx context.Context, req module.Request, text string) (missed []string, err error) {
	feeds, err := c.store.feeds(ctx, req.Message.Community)
	if err != nil {
		return nil, err
	}

	for _, feed := range feeds {
		err = req.Chat.Publish(ctx, feed.Address, text)
		if err == nil {
			continue
		}

		c.log.WarnContext(ctx, "connect: news not sent", "to", feed.Address, "error", err)

		missed = append(missed, fmt.Sprintf("- %s: %s", feed.Name, reason(err)))
	}

	return missed, nil
}
