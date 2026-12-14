package fake

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// The community every Server holds.
const (
	Community bot.Address = "community"
	// General is the lobby. Announcements and ModLog are its other channels.
	General       bot.Address = "general"
	Announcements bot.Address = "announcements"
	ModLog        bot.Address = "mod-log"
	// Lounge is where members call each other.
	Lounge bot.Address = "lounge"

	// Owner may do everything. Ana and Luis are ordinary members.
	Owner bot.Address = "owner"
	Ana   bot.Address = "ana"
	Luis  bot.Address = "luis"

	// Gamers is a role below the bot's. Staff is above it.
	Gamers bot.Address = "gamers"
	Staff  bot.Address = "staff"

	// News is the one broadcast a Group may post in.
	News bot.Address = "news"
)

// NewsLink is the link of News.
const NewsLink = "https://example.com/channel/news"

var (
	_ bot.Community = (*Server)(nil)
	_ bot.Roles     = (*Server)(nil)
	_ bot.Channels  = (*Server)(nil)
	_ bot.TimeOuts  = (*Server)(nil)
	_ bot.Calls     = (*Server)(nil)
	_ bot.ChatMaker = (*Server)(nil)

	_ bot.Community  = (*Group)(nil)
	_ bot.Broadcasts = (*Group)(nil)
	_ bot.ChatMaker  = (*Group)(nil)
	_ bot.Founder    = (*Group)(nil)
)

// Member is a member of a Server's community.
type Member struct {
	Roles []bot.Address
	// Muted is when the member's timeout ends, or zero.
	Muted time.Time
}

// Server is a Client whose account also manages a community. Addresses double
// as names, so "@ana" mentions Ana.
type Server struct {
	*Client

	mu      sync.Mutex
	members map[bot.Address]Member
	// call is what happens in the call in Lounge, or nil while there is none.
	call <-chan bot.CallEvent
	// made holds the places the bot created, by link.
	made map[string]bot.Address
	// private is set while nobody can be added to a group.
	private bool
}

func NewServer() *Server {
	return &Server{
		Client:  New(),
		members: map[bot.Address]Member{Owner: {}, Ana: {}, Luis: {}},
		made:    make(map[string]bot.Address),
	}
}

// Group is the Transport of a Server on a service whose communities have only
// members, such as WhatsApp.
type Group struct {
	*Client

	server *Server
}

// Group returns s without its roles, channels and timeouts.
func (s *Server) Group() *Group { return &Group{Client: s.Client, server: s} }

func (g *Group) FindMember(ctx context.Context, community bot.Address, ref string) (bot.Entity, error) {
	return g.server.FindMember(ctx, community, ref)
}

func (g *Group) Authorize(
	ctx context.Context, community, actor bot.Address, action bot.Action, target bot.Address,
) error {
	return g.server.Authorize(ctx, community, actor, action, target)
}

func (g *Group) Kick(ctx context.Context, community, member bot.Address, reason string) error {
	return g.server.Kick(ctx, community, member, reason)
}

func (g *Group) FindAnnouncements(ctx context.Context, community bot.Address) (bot.Entity, error) {
	return g.server.FindAnnouncements(ctx, community)
}

func (g *Group) CreateChat(_ context.Context, _, _ bot.Address, name string) (bot.NewPlace, error) {
	return g.server.create("", name), nil
}

func (g *Group) CreateCommunity(_ context.Context, _ bot.Address, name string) (bot.NewPlace, error) {
	return g.server.create("", name), nil
}

func (g *Group) CreateBroadcast(_ context.Context, name string) (bot.NewPlace, error) {
	place := g.server.create("the channel ", name)
	place.Pending = false

	return place, nil
}

func (g *Group) FindBroadcast(_ context.Context, link string) (bot.Entity, error) {
	if place, made := g.server.Made()[link]; made {
		return entity("the channel ", place), nil
	}

	if link != NewsLink {
		return bot.Entity{}, bot.Deny("I may not post in that channel.")
	}

	return bot.Entity{Address: News, Name: string(News), Mention: "the channel " + string(News)}, nil
}

// Post delivers text as from's message in channel.
func (s *Server) Post(from, channel bot.Address, text string) bot.Message {
	return s.Deliver(bot.Message{
		Chat: channel, Sender: from, PushName: string(from), Group: true, Community: Community, Text: text,
	})
}

// Join adds a member and reports it to the bot.
func (s *Server) Join(name string) {
	user := bot.Address(name)

	s.mu.Lock()
	s.members[user] = Member{}
	s.mu.Unlock()

	s.Emit(bot.MemberJoined{
		Community: Community, Lobby: General, User: user, Name: name, Mention: mention("@", user),
	})
}

// Call puts everyone in a call where events happen. Closing events ends it.
func (s *Server) Call(events <-chan bot.CallEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.call = events
}

func (s *Server) Listen(ctx context.Context, _, _ bot.Address, handle func(bot.CallEvent) error) error {
	s.mu.Lock()
	events := s.call
	s.mu.Unlock()

	if events == nil {
		return bot.Refuse("Join a call first, then ask me again.")
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case event, more := <-events:
			if !more {
				return nil
			}

			err := handle(event)
			if err != nil {
				return err
			}
		}
	}
}

// CreateChat makes a channel, which everyone in the server sees without a link.
func (s *Server) CreateChat(_ context.Context, _, _ bot.Address, name string) (bot.NewPlace, error) {
	place := s.create("#", name)

	return bot.NewPlace{Entity: place.Entity}, nil
}

// KeepPrivate makes everyone's privacy settings refuse to be added to a group.
func (s *Server) KeepPrivate() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.private = true
}

// Made returns the places the bot created, by link.
func (s *Server) Made() map[string]bot.Address {
	s.mu.Lock()
	defer s.mu.Unlock()

	return maps.Clone(s.made)
}

// Members returns the community's members by address.
func (s *Server) Members() map[bot.Address]Member {
	s.mu.Lock()
	defer s.mu.Unlock()

	return maps.Clone(s.members)
}

func (s *Server) FindMember(_ context.Context, _ bot.Address, ref string) (bot.Entity, error) {
	user := bot.Address(strings.TrimPrefix(ref, "@"))

	_, found := s.Members()[user]
	if !found {
		return bot.Entity{}, bot.Refuse("I can't find the member %s here.", ref)
	}

	return entity("@", user), nil
}

func (*Server) FindRole(_ context.Context, _ bot.Address, ref string) (bot.Entity, error) {
	role := bot.Address(strings.ToLower(strings.TrimPrefix(ref, "@")))
	if role != Gamers && role != Staff {
		return bot.Entity{}, bot.Refuse("I can't find the role %s here.", ref)
	}

	return entity("@", role), nil
}

func (s *Server) FindChannel(_ context.Context, _ bot.Address, ref string) (bot.Entity, error) {
	channel := bot.Address(strings.TrimPrefix(ref, "#"))

	made := slices.Collect(maps.Values(s.Made()))
	if !slices.Contains(append(made, General, Announcements, ModLog), channel) {
		return bot.Entity{}, bot.Refuse("I can't find the channel %s here.", ref)
	}

	return entity("#", channel), nil
}

func (*Server) FindAnnouncements(context.Context, bot.Address) (bot.Entity, error) {
	return entity("#", Announcements), nil
}

func (*Server) Authorize(_ context.Context, _, actor bot.Address, action bot.Action, target bot.Address) error {
	if actor != Owner {
		return bot.Deny("You don't have permission to do that here.")
	}

	if target == Owner && action != bot.GrantRole {
		return bot.Deny("You can't do that to the server's owner.")
	}

	if target == Staff && action == bot.GrantRole {
		return bot.Deny("My own role must be above @staff.")
	}

	return nil
}

func (s *Server) GiveRole(_ context.Context, _, member, role bot.Address) error {
	return s.update(member, func(m *Member) { m.Roles = append(slices.Clone(m.Roles), role) })
}

func (s *Server) TakeRole(_ context.Context, _, member, role bot.Address) error {
	return s.update(member, func(m *Member) {
		m.Roles = slices.DeleteFunc(slices.Clone(m.Roles), func(held bot.Address) bool { return held == role })
	})
}

func (s *Server) TimeOut(_ context.Context, _, member bot.Address, until time.Time, _ string) error {
	return s.update(member, func(m *Member) { m.Muted = until })
}

func (s *Server) Kick(_ context.Context, _, member bot.Address, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.members, member)

	return nil
}

func (s *Server) create(sigil, name string) bot.NewPlace {
	s.mu.Lock()
	defer s.mu.Unlock()

	address := bot.Address(strings.ReplaceAll(strings.ToLower(name), " ", "-"))
	link := "https://example.com/join/" + string(address)
	s.made[link] = address

	return bot.NewPlace{Entity: entity(sigil, address), Link: link, Pending: s.private}
}

func (s *Server) update(user bot.Address, change func(*Member)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	member, found := s.members[user]
	if !found {
		return bot.Refuse("%s is not here.", user)
	}

	change(&member)
	s.members[user] = member

	return nil
}

func entity(sigil string, address bot.Address) bot.Entity {
	return bot.Entity{Address: address, Name: string(address), Mention: mention(sigil, address)}
}

func mention(sigil string, address bot.Address) string { return sigil + string(address) }
