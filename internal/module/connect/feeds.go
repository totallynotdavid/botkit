package connect

import (
	"context"
	"errors"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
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

// saveFeed records feed as one of own. One that is connected again keeps its
// place in the list.
func (s *store) saveFeed(ctx context.Context, own messaging.Address, feed messaging.Entity) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO connected_feeds (community, feed, name) VALUES (?, ?, ?)
		ON CONFLICT(community, feed) DO UPDATE SET name = excluded.name`, own, feed.Address, feed.Name)
	if err != nil {
		return fmt.Errorf("connect %s to feed %s: %w", own, feed.Address, err)
	}

	return nil
}

func (s *store) removeFeed(ctx context.Context, own, feed messaging.Address) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM connected_feeds WHERE community = ? AND feed = ?`, own, feed)
	if err != nil {
		return fmt.Errorf("disconnect %s from feed %s: %w", own, feed, err)
	}

	return nil
}

// feeds returns the feeds of own, oldest first. Name is what a list shows.
func (s *store) feeds(ctx context.Context, own messaging.Address) (feeds []messaging.Entity, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT feed, name FROM connected_feeds WHERE community = ? ORDER BY rowid`, own)
	if err != nil {
		return nil, fmt.Errorf("list feeds of %s: %w", own, err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var each messaging.Entity

		err = rows.Scan(&each.Address, &each.Name)
		if err != nil {
			return nil, fmt.Errorf("read feed of %s: %w", own, err)
		}

		feeds = append(feeds, each)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list feeds of %s: %w", own, err)
	}

	return feeds, nil
}
