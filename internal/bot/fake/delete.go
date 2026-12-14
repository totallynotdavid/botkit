package fake

import (
	"context"
	"slices"

	"github.com/totallynotdavid/botkit/internal/bot"
)

func (s *Server) DeleteChat(_ context.Context, _, chat bot.Address) error {
	s.delete(chat)

	return nil
}

func (g *Group) DeleteChat(_ context.Context, _, chat bot.Address) error {
	g.server.delete(chat)

	return nil
}

func (g *Group) DeleteCommunity(_ context.Context, community bot.Address) ([]bot.Address, error) {
	g.server.delete(community)

	return []bot.Address{Announcements}, nil
}

func (g *Group) DeleteBroadcast(_ context.Context, channel bot.Address) error {
	g.server.delete(channel)

	return nil
}

func (s *Server) delete(place bot.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	gone := func(one bot.Address) bool { return one == place }

	delete(s.made, joinLink(place))
	s.chats = slices.DeleteFunc(s.chats, gone)
	s.readOnly = slices.DeleteFunc(s.readOnly, gone)
}
