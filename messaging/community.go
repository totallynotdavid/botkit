package messaging

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNoCommunity is returned by CommunityAt when the service has no communities
// the bot can manage.
var ErrNoCommunity = errors.New("the transport cannot manage a community")

// CommunityAt returns the operations of community, which transport reaches, or
// ErrNoCommunity.
//
//nolint:ireturn // the capability is an interface each transport implements.
func CommunityAt(transport Transport, community Address) (Community, error) {
	service, err := ServiceFor(transport, community)
	if err != nil {
		return nil, fmt.Errorf("find the community: %w", err)
	}

	found, ok := service.(Community)
	if !ok {
		return nil, ErrNoCommunity
	}

	return found, nil
}

// Community is an optional Transport capability: a service whose groups have
// members the bot can look up and remove, such as a Discord server or a
// WhatsApp group. The app reaches it with Chat.Community.
//
// Every such service has these operations. What only some have is an interface
// of its own, which the app finds with a type assertion: Roles, Channels,
// ChatMaker, ChatLinker, Invites, Founder, TimeOuts, Calls, Players, Self and
// Subgroups.
//
// An error for the user to read, such as an unknown role or a missing
// permission, is a *RefusalError.
type Community interface {
	// FindMember turns what a user typed, a mention or an ID, into a member of
	// community. FindRole and FindChannel do the same for theirs.
	FindMember(ctx context.Context, community Address, ref string) (Entity, error)
	// Authorize refuses action unless the service's own permissions let both
	// actor and the bot do it to target: the member, role or chat that action
	// names, and "" for ManageCommunity, DeleteMessages and
	// ArrangeChats.
	Authorize(ctx context.Context, community, actor Address, action Action, target Address) error
	Kick(ctx context.Context, community, member Address, reason string) error
	// FindAnnouncements returns the chat where community tells its members news,
	// which is its only chat if it has one. It refuses a chat the bot cannot
	// write in.
	FindAnnouncements(ctx context.Context, community Address) (Entity, error)
	// CommunityName returns what people call community. Its admins choose it, so
	// two communities can have the same one.
	CommunityName(ctx context.Context, community Address) (string, error)
}

// Self is an optional Community capability that reports the bot's own address
// on the service, or "" while it has none. As the actor of Authorize, it asks what
// the bot may do when no person asked for it.
type Self interface {
	SelfAddress() Address
}

// Subgroups is an optional Community capability: a service where a chat has members
// and admins of its own, such as a group of a WhatsApp community.
type Subgroups interface {
	// Subgroup returns the address that makes the operations of Community reach
	// only chat, and not the community that it belongs to.
	Subgroup(chat Address) Address
}

// Roles is a Community whose members have roles.
type Roles interface {
	// FindRole also takes the role's name.
	FindRole(ctx context.Context, community Address, ref string) (Entity, error)
	GiveRole(ctx context.Context, community, member, role Address) error
	TakeRole(ctx context.Context, community, member, role Address) error
}

// Channels is a Community with several chats.
type Channels interface {
	// FindChannel refuses a channel the bot cannot write in.
	FindChannel(ctx context.Context, community Address, ref string) (Entity, error)
	// ListChannels returns the chats of community that the bot is in.
	ListChannels(ctx context.Context, community Address) ([]Entity, error)
}

// Invites is a Community that people enter with a link.
type Invites interface {
	// Invite returns a link to chat, or to the community as a whole when chat is
	// the community itself.
	Invite(ctx context.Context, community, chat Address) (Invite, error)
}

// Invite is a link that lets a person in.
type Invite struct {
	Link string
	// Lasts is how long the link works. Zero is until somebody revokes it.
	Lasts time.Duration
}

// ErrNoBroadcasts is returned by Chat.FindBroadcast when no service of the bot
// has feeds.
var ErrNoBroadcasts = errors.New("the transport has no feeds")

// Broadcasts is an optional Transport capability: a service with public,
// post-only feeds that belong to no community, such as WhatsApp channels. The
// app reaches it with Chat.FindBroadcast.
type Broadcasts interface {
	// FindBroadcast finds a feed by its link. It refuses one the bot may not post
	// in.
	FindBroadcast(ctx context.Context, link string) (Broadcast, error)
}

// Broadcast is a feed the bot may post in.
type Broadcast struct {
	Entity

	// Own reports that the bot made the feed and its operator did not open it to
	// the communities the bot serves. Anyone can read the link of a public feed,
	// so the app asks more of a person than to know it.
	Own bool
}

// ChatMaker is a Community where the bot makes chats and deletes them. Both
// actions need ArrangeChats.
type ChatMaker interface {
	// CreateChat makes a chat that every member can enter. creator becomes its
	// admin on a service where a chat has admins of its own.
	CreateChat(ctx context.Context, community, creator Address, spec ChatSpec) (NewPlace, error)
	// DeleteChat deletes chat for everyone in it. It succeeds when the chat is
	// already gone.
	DeleteChat(ctx context.Context, community, chat Address) error
}

// ChatSpec describes a chat to make.
type ChatSpec struct {
	Name string
	// Announcements makes a chat that every member reads and only the people who
	// run the community and the bot write in.
	Announcements bool
	// Private makes a chat that only Members, the holders of Roles, the people
	// who run the community and the bot can see. Only Discord has such chats,
	// and it excludes Announcements.
	Private bool
	Members []Address
	Roles   []Address
}

// ChatLinker is a Community that takes in chats which already exist, such as a
// WhatsApp community. Both actions need ArrangeChats.
type ChatLinker interface {
	// LinkChat puts the chat that ref names into community. actor and the bot
	// must both be admins of that chat. A chat that actor is no admin of gets the
	// same refusal as one that does not exist, so the bot never tells who it
	// talks to elsewhere.
	LinkChat(ctx context.Context, community, actor Address, ref string) (Entity, error)
	// UnlinkChat takes chat out of community. The chat keeps its members.
	UnlinkChat(ctx context.Context, community, chat Address) error
}

// Founder is a Community on a service where the bot's own account can start
// communities and broadcasts, such as WhatsApp. They belong to that account, so
// the app decides who may ask for one: the service has no permission for it.
type Founder interface {
	// CreateCommunity starts a community with founder as an admin.
	CreateCommunity(ctx context.Context, founder Address, name string) (NewPlace, error)
	// CreateBroadcast starts a feed the bot may post in.
	CreateBroadcast(ctx context.Context, name string) (NewPlace, error)
	// DeleteCommunity ends community and returns the chats that closed with it,
	// such as its announcements. Its other chats stay, each on its own. Like
	// DeleteBroadcast, it succeeds when the place is already gone.
	DeleteCommunity(ctx context.Context, community Address) (closed []Address, err error)
	DeleteBroadcast(ctx context.Context, channel Address) error
}

// NewPlace is a community, a chat or a broadcast the bot just made.
type NewPlace struct {
	Entity

	// Link lets a person in. It is empty when nobody needs one.
	Link string
	// Pending is set when the service did not make the person who asked an admin,
	// for example because their privacy settings keep the bot from adding them.
	Pending bool
}

// TimeOuts is a Community that can keep one member from writing.
type TimeOuts interface {
	// TimeOut stops member from writing until the given time. The zero time lifts
	// a timeout.
	TimeOut(ctx context.Context, community, member Address, until time.Time, reason string) error
}

// Calls is a Community whose members talk in calls.
type Calls interface {
	// Listen joins the call user is in and gives handle what happens there, one
	// event at a time. The first is a CallJoined with everyone in the call. Those
	// who come later get one of their own, and only what people say after handle
	// returned from theirs is heard, so handle can tell them first.
	//
	// Listen leaves the call and returns when ctx is done, when the last person
	// left, or when the service took the bot out, with a nil error. It returns
	// the error of handle, which must not block on anything slower than a message.
	Listen(ctx context.Context, community, user Address, handle func(CallEvent) error) error
}

// Players is a Community whose calls the bot can play sound in.
type Players interface {
	// Enter joins the call user is in, to play there. The bot is in one call of a
	// community at a time, whether it listens or plays.
	Enter(ctx context.Context, community, user Address) (Player, error)
}

// ErrCallOver says there is nobody left to play to: the last person left, or the
// service took the bot out of the call.
var ErrCallOver = errors.New("messaging: the call is over")

// Player is the bot in a call it plays in. Call Leave when done with it.
type Player interface {
	Where() Entity
	// Audience lists the people in the call, bots apart.
	Audience(ctx context.Context) ([]Address, error)
	// Play plays audio, an Ogg file of Opus packets of 20 ms, and returns once all
	// of it was sent. It returns the error of ctx when that ends first, and
	// ErrCallOver when there is nobody left to hear.
	Play(ctx context.Context, audio []byte) error
	Leave(ctx context.Context)
}

// CallEvent is a CallJoined or a CallSpoken.
type CallEvent interface{ callEvent() }

// CallJoined says who is in the call now that was not before.
type CallJoined struct {
	// Call is the call's own chat, which those in the call can read.
	Call   Entity
	People []Entity
}

// CallSpoken is what one person said until they paused.
type CallSpoken struct {
	Speaker Entity
	Audio   []byte
	// MIME is the type of Audio.
	MIME string
}

func (CallJoined) callEvent() {}
func (CallSpoken) callEvent() {}

// Entity is a member, a role or a channel of a community.
type Entity struct {
	Address Address
	Name    string
	// Mention is the text that links to the entity inside a message.
	Mention string
}

// Action is something a member asks the bot to do that the service guards with
// a permission.
type Action int

const (
	// ManageCommunity is changing what the bot does in the community.
	ManageCommunity Action = iota + 1
	// GrantRole is giving the target role to members.
	GrantRole
	// WarnMember is warning the target member. Only the bot records it.
	WarnMember
	TimeOutMember
	KickMember
	// BanMember is removing the target member and keeping them out. See Bans.
	BanMember
	// DeleteMessages is removing what other members wrote. See Chat.Delete.
	DeleteMessages
	// ArrangeChats is making or deleting a chat in the community, adding one to it
	// or taking one out.
	ArrangeChats
	// InvitePeople is getting a link to the target chat, or to the community when
	// the target is the community.
	InvitePeople
	// JoinCall is entering the call the actor is in.
	JoinCall
	// SpeakInCall is being heard in that call. See Players.
	SpeakInCall
)

// RefusalError says no to a user in words written for them. Command answers with the
// text instead of treating it as a failure.
type RefusalError struct {
	Text string
	// Denied is set when the cause is a missing permission, not the request.
	Denied bool
}

func (e *RefusalError) Error() string { return e.Text }

// Refuse returns a *RefusalError for a request that cannot be done as asked.
func Refuse(format string, args ...any) error {
	return &RefusalError{Text: fmt.Sprintf(format, args...)}
}

// Deny returns a *RefusalError for a request that lacks a permission.
func Deny(format string, args ...any) error {
	return &RefusalError{Text: fmt.Sprintf(format, args...), Denied: true}
}

// Bans is a Community that can keep a removed member out.
type Bans interface {
	// Ban removes member and refuses their return until Unban.
	Ban(ctx context.Context, community, member Address, reason string) error
	Unban(ctx context.Context, community, member Address) error
}
