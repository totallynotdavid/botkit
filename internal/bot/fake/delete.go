package fake

import (
	"context"
	"slices"

	"github.com/totallynotdavid/botkit/messaging"
)

func (s *Server) DeleteChat(_ context.Context, _, chat messaging.Address) error {
	s.delete(chat)

	return nil
}

func (g *Group) DeleteChat(_ context.Context, _, chat messaging.Address) error {
	g.server.delete(chat)

	return nil
}

func (g *Group) DeleteCommunity(_ context.Context, community messaging.Address) ([]messaging.Address, error) {
	g.server.delete(community)

	return []messaging.Address{Announcements}, nil
}

func (g *Group) DeleteBroadcast(_ context.Context, channel messaging.Address) error {
	g.server.delete(channel)

	return nil
}

func (s *Server) delete(place messaging.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	gone := func(one messaging.Address) bool { return one == place }

	delete(s.made, joinLink(place))
	s.chats = slices.DeleteFunc(s.chats, gone)
	s.readOnly = slices.DeleteFunc(s.readOnly, gone)
}
