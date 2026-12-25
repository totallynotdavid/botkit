package fake

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// The community every Server holds.
const (
	Community messaging.Address = "community"
	// General is the lobby. Announcements and ModLog are its other channels.
	General       messaging.Address = "general"
	Announcements messaging.Address = "announcements"
	ModLog        messaging.Address = "mod-log"
	// Lounge is where members call each other.
	Lounge messaging.Address = "lounge"

	// Owner may do everything. Ana and Luis are ordinary members.
	Owner messaging.Address = "owner"
	Ana   messaging.Address = "ana"
	Luis  messaging.Address = "luis"

	// Gamers is a role below the bot's. Staff is above it.
	Gamers messaging.Address = "gamers"
	Staff  messaging.Address = "staff"

	// News is the one broadcast a Group may post in.
	News messaging.Address = "news"

	// Outside is a group in no community that Owner is an admin of.
	Outside messaging.Address = "outside"
)

// NewsLink is the link of News.
const NewsLink = "https://example.com/channel/news"

var (
	_ messaging.Community = (*Server)(nil)
	_ messaging.Roles     = (*Server)(nil)
	_ messaging.Channels  = (*Server)(nil)
	_ messaging.TimeOuts  = (*Server)(nil)
	_ messaging.Calls     = (*Server)(nil)
	_ messaging.ChatMaker = (*Server)(nil)
	_ messaging.Invites   = (*Server)(nil)
	_ messaging.Self      = (*Server)(nil)

	_ messaging.Community  = (*Group)(nil)
	_ messaging.Channels   = (*Group)(nil)
	_ messaging.Invites    = (*Group)(nil)
	_ messaging.ChatLinker = (*Group)(nil)
	_ messaging.Broadcasts = (*Group)(nil)
	_ messaging.ChatMaker  = (*Group)(nil)
	_ messaging.Founder    = (*Group)(nil)
	_ messaging.Self       = (*Group)(nil)
)

// Member is a member of a Server's community.
type Member struct {
	// Name is what people read, where it is not the address.
	Name  string
	Roles []messaging.Address
	// Muted is when the member's timeout ends, or zero.
	Muted time.Time
}

// Server is a Client whose account also manages a community. Addresses double
// as names, so "@ana" mentions Ana.
type Server struct {
	*Client

	mu      sync.Mutex
	members map[messaging.Address]Member
	// kicked and banned are the members the bot removed, in order.
	kicked []messaging.Address
	banned []messaging.Address
	// call is what happens in the call in Lounge, or nil while there is none.
	call <-chan messaging.CallEvent
	// stage is the same call as the bot plays in it.
	stage stage
	// made holds the places the bot created, by link.
	made map[string]messaging.Address
	// chats are those of the community.
	chats []messaging.Address
	// readOnly are the chats the bot made for announcements.
	readOnly []messaging.Address
	// closed holds what was asked of each private chat.
	closed map[messaging.Address]messaging.ChatSpec
	// private is set while nobody can be added to a group.
	private bool
}

func NewServer() *Server {
	return &Server{
		Client:  New(),
		members: map[messaging.Address]Member{Owner: {}, Ana: {}, Luis: {}},
		made:    make(map[string]messaging.Address),
		closed:  make(map[messaging.Address]messaging.ChatSpec),
		stage:   stage{changed: make(chan struct{})},
		chats:   []messaging.Address{General, Announcements, ModLog},
	}
}

// SendButtons is on Server and not on Client, so a Group has none, as WhatsApp.
func (s *Server) SendButtons(
	_ context.Context, recipient messaging.Address, text string, buttons []messaging.Button,
) error {
	return s.record(func() {
		s.texts[s.nextID()] = len(s.sent)
		s.buttons[len(s.sent)] = slices.Clone(buttons)
		s.sent = append(s.sent, Sent{To: recipient, Text: text})
	})
}

// Group is the Transport of a Server on a service whose communities hold members
// and groups, but no roles, such as WhatsApp.
type Group struct {
	*Client

	server *Server
}

// Group returns s without its roles, calls and timeouts.
func (s *Server) Group() *Group { return &Group{Client: s.Client, server: s} }

func (g *Group) FindMember(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	return g.server.FindMember(ctx, community, ref)
}

func (g *Group) Authorize(
	ctx context.Context, community, actor messaging.Address, action messaging.Action, target messaging.Address,
) error {
	return g.server.Authorize(ctx, community, actor, action, target)
}

func (g *Group) Kick(ctx context.Context, community, member messaging.Address, reason string) error {
	return g.server.Kick(ctx, community, member, reason)
}

// SelfAddress returns OwnAddress.
func (*Group) SelfAddress() messaging.Address { return OwnAddress }

func (g *Group) FindAnnouncements(ctx context.Context, community messaging.Address) (messaging.Entity, error) {
	return g.server.FindAnnouncements(ctx, community)
}

func (g *Group) CommunityName(ctx context.Context, community messaging.Address) (string, error) {
	return g.server.CommunityName(ctx, community)
}

func (g *Group) FindChannel(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	found, err := g.server.FindChannel(ctx, community, ref)

	return entity("", found.Address), err
}

func (g *Group) ListChannels(context.Context, messaging.Address) ([]messaging.Entity, error) {
	return g.server.list(""), nil
}

// Invite returns a link that works until somebody revokes it.
func (*Group) Invite(_ context.Context, _, chat messaging.Address) (messaging.Invite, error) {
	return messaging.Invite{Link: joinLink(chat)}, nil
}

func (g *Group) LinkChat(_ context.Context, _, _ messaging.Address, ref string) (messaging.Entity, error) {
	if ref != string(Outside) {
		return messaging.Entity{}, messaging.Refuse("I can't find a group called %s.", ref)
	}

	g.server.mu.Lock()
	defer g.server.mu.Unlock()

	g.server.chats = append(g.server.chats, Outside)

	return entity("", Outside), nil
}

func (g *Group) UnlinkChat(_ context.Context, _, chat messaging.Address) error {
	g.server.mu.Lock()
	defer g.server.mu.Unlock()

	g.server.chats = slices.DeleteFunc(g.server.chats, func(one messaging.Address) bool { return one == chat })

	return nil
}

func (g *Group) CreateChat(_ context.Context, _, _ messaging.Address, spec messaging.ChatSpec) (messaging.NewPlace, error) {
	return g.server.createChat("", spec), nil
}

func (g *Group) CreateCommunity(_ context.Context, _ messaging.Address, name string) (messaging.NewPlace, error) {
	return g.server.create("", name), nil
}

func (g *Group) CreateBroadcast(_ context.Context, name string) (messaging.NewPlace, error) {
	place := g.server.create("the channel ", name)
	place.Pending = false

	return place, nil
}

// FindBroadcast finds News, which is open to every community, and what the bot
// made.
func (g *Group) FindBroadcast(_ context.Context, link string) (messaging.Broadcast, error) {
	if place, made := g.server.Made()[link]; made {
		return messaging.Broadcast{Entity: entity("the channel ", place), Own: true}, nil
	}

	if link != NewsLink {
		return messaging.Broadcast{}, messaging.Deny("I may not post in that channel.")
	}

	return messaging.Broadcast{Entity: entity("the channel ", News)}, nil
}

// Post delivers text as from's message in channel.
func (s *Server) Post(from, channel messaging.Address, text string) messaging.Message {
	return s.Deliver(messaging.Message{
		Chat: channel, Sender: from, PushName: string(from), Group: true, Community: Community, Text: text,
	})
}

// AddMember adds user to the community without triggering a join event.
func (s *Server) AddMember(user messaging.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.members[user] = Member{}
}

// SelfAddress returns OwnAddress.
func (*Server) SelfAddress() messaging.Address { return OwnAddress }

// Join adds a member and reports it to the bot.
func (s *Server) Join(name string) {
	user := messaging.Address(name)

	s.mu.Lock()
	s.members[user] = Member{}
	s.mu.Unlock()

	s.Emit(messaging.MemberJoined{
		Community: Community, Lobby: General, User: user, Name: name, Mention: mention("@", user),
	})
}

// Call puts everyone in a call where events happen. Closing events ends it.
func (s *Server) Call(events <-chan messaging.CallEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.call = events
}

func (s *Server) Listen(ctx context.Context, _, _ messaging.Address, handle func(messaging.CallEvent) error) error {
	s.mu.Lock()
	events := s.call
	s.mu.Unlock()

	if events == nil {
		return messaging.Refuse("Join a call first, then ask me again.")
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
func (s *Server) CreateChat(_ context.Context, _, _ messaging.Address, spec messaging.ChatSpec) (messaging.NewPlace, error) {
	place := s.createChat("#", spec)

	return messaging.NewPlace{Entity: place.Entity}, nil
}

func (s *Server) ListChannels(context.Context, messaging.Address) ([]messaging.Entity, error) {
	return s.list("#"), nil
}

// Invite returns a link that works for a week.
func (*Server) Invite(_ context.Context, _, chat messaging.Address) (messaging.Invite, error) {
	return messaging.Invite{Link: joinLink(chat), Lasts: 7 * 24 * time.Hour}, nil
}

// KeepPrivate makes everyone's privacy settings refuse to be added to a group.
func (s *Server) KeepPrivate() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.private = true
}

// Made returns the places the bot created, by link.
func (s *Server) Made() map[string]messaging.Address {
	s.mu.Lock()
	defer s.mu.Unlock()

	return maps.Clone(s.made)
}

// ReadOnly returns the chats the bot made for announcements.
func (s *Server) ReadOnly() []messaging.Address {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.readOnly)
}

// Members returns the community's members by address.
func (s *Server) Members() map[messaging.Address]Member {
	s.mu.Lock()
	defer s.mu.Unlock()

	return maps.Clone(s.members)
}

func (s *Server) FindMember(_ context.Context, _ messaging.Address, ref string) (messaging.Entity, error) {
	user := messaging.Address(strings.TrimPrefix(ref, "@"))

	member, found := s.Members()[user]
	if !found {
		return messaging.Entity{}, messaging.Refuse("I can't find the member %s here.", ref)
	}

	named := entity("@", user)
	if member.Name != "" {
		named.Name = member.Name
	}

	return named, nil
}

// Rename makes people read name for the member at user.
func (s *Server) Rename(user messaging.Address, name string) error {
	return s.update(user, func(member *Member) { member.Name = name })
}

func (*Server) FindRole(_ context.Context, _ messaging.Address, ref string) (messaging.Entity, error) {
	role := messaging.Address(strings.ToLower(strings.TrimPrefix(ref, "@")))
	if role != Gamers && role != Staff {
		return messaging.Entity{}, messaging.Refuse("I can't find the role %s here.", ref)
	}

	return entity("@", role), nil
}

func (s *Server) FindChannel(_ context.Context, _ messaging.Address, ref string) (messaging.Entity, error) {
	channel := messaging.Address(strings.TrimPrefix(ref, "#"))

	if !slices.Contains(s.list("#"), entity("#", channel)) {
		return messaging.Entity{}, messaging.Refuse("I can't find the channel %s here.", ref)
	}

	return entity("#", channel), nil
}

func (*Server) FindAnnouncements(context.Context, messaging.Address) (messaging.Entity, error) {
	return entity("#", Announcements), nil
}

// CommunityName returns the address, since addresses double as names.
func (*Server) CommunityName(_ context.Context, community messaging.Address) (string, error) {
	return string(community), nil
}

func (*Server) Authorize(_ context.Context, _, actor messaging.Address, action messaging.Action, target messaging.Address) error {
	if actor != Owner && actor != OwnAddress {
		return messaging.Deny("You don't have permission to do that here.")
	}

	if target == Owner && action != messaging.GrantRole {
		return messaging.Deny("You can't do that to the server's owner.")
	}

	if target == Staff && action == messaging.GrantRole {
		return messaging.Deny("My own role must be above @staff.")
	}

	return nil
}

func (s *Server) GiveRole(_ context.Context, _, member, role messaging.Address) error {
	return s.update(member, func(m *Member) { m.Roles = append(slices.Clone(m.Roles), role) })
}

func (s *Server) TakeRole(_ context.Context, _, member, role messaging.Address) error {
	return s.update(member, func(m *Member) {
		m.Roles = slices.DeleteFunc(slices.Clone(m.Roles), func(held messaging.Address) bool { return held == role })
	})
}

func (s *Server) TimeOut(_ context.Context, _, member messaging.Address, until time.Time, _ string) error {
	return s.update(member, func(m *Member) { m.Muted = until })
}

func (s *Server) Kick(_ context.Context, _, member messaging.Address, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.members, member)
	s.kicked = append(s.kicked, member)

	return nil
}

func (s *Server) Ban(_ context.Context, _, member messaging.Address, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.members, member)
	s.banned = append(s.banned, member)

	return nil
}

func (s *Server) Unban(_ context.Context, _, member messaging.Address) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.banned = slices.DeleteFunc(s.banned, func(held messaging.Address) bool { return held == member })

	return nil
}

// Removed returns the members the bot kicked and those it banned.
func (s *Server) Removed() (kicked, banned []messaging.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.kicked), slices.Clone(s.banned)
}

// Sees reports whether member can see chat.
func (s *Server) Sees(member, chat messaging.Address) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	spec, private := s.closed[chat]

	switch {
	case !slices.Contains(s.chats, chat):
		return false
	case !private, member == Owner, slices.Contains(spec.Members, member):
		return true
	default:
		return slices.ContainsFunc(s.members[member].Roles, func(held messaging.Address) bool {
			return slices.Contains(spec.Roles, held)
		})
	}
}

func (s *Server) create(sigil, name string) messaging.NewPlace {
	s.mu.Lock()
	defer s.mu.Unlock()

	address := messaging.Address(strings.ReplaceAll(strings.ToLower(name), " ", "-"))
	link := joinLink(address)
	s.made[link] = address

	return messaging.NewPlace{Entity: entity(sigil, address), Link: link, Pending: s.private}
}

// createChat makes a place in the community.
func (s *Server) createChat(sigil string, spec messaging.ChatSpec) messaging.NewPlace {
	place := s.create(sigil, spec.Name)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.chats = append(s.chats, place.Address)
	if spec.Private {
		s.closed[place.Address] = spec
	}

	if spec.Announcements {
		s.readOnly = append(s.readOnly, place.Address)
	}

	return place
}

func (s *Server) list(sigil string) []messaging.Entity {
	s.mu.Lock()
	defer s.mu.Unlock()

	chats := make([]messaging.Entity, 0, len(s.chats))
	for _, chat := range s.chats {
		chats = append(chats, entity(sigil, chat))
	}

	return chats
}

func joinLink(chat messaging.Address) string { return "https://example.com/join/" + string(chat) }

func (s *Server) update(user messaging.Address, change func(*Member)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	member, found := s.members[user]
	if !found {
		return messaging.Refuse("%s is not here.", user)
	}

	change(&member)
	s.members[user] = member

	return nil
}

func entity(sigil string, address messaging.Address) messaging.Entity {
	return messaging.Entity{Address: address, Name: string(address), Mention: mention(sigil, address)}
}

func mention(sigil string, address messaging.Address) string { return sigil + string(address) }
