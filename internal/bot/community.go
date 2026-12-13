package bot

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
	if host, joined := transport.(CommunityHost); joined {
		found, err := host.CommunityOf(community)
		if err != nil {
			return nil, fmt.Errorf("find the community: %w", err)
		}

		return found, nil
	}

	found, ok := transport.(Community)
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
// of its own, which the app finds with a type assertion: Roles, Channels and
// TimeOuts.
//
// An error for the user to read, such as an unknown role or a missing
// permission, is a *RefusalError.
type Community interface {
	// FindMember turns what a user typed, a mention or an ID, into a member of
	// community. FindRole and FindChannel do the same for theirs.
	FindMember(ctx context.Context, community Address, ref string) (Entity, error)
	// Authorize refuses action unless the service's own permissions let both
	// actor and the bot do it to target, which is the member or role that action
	// names and "" for ManageCommunity.
	Authorize(ctx context.Context, community, actor Address, action Action, target Address) error
	Kick(ctx context.Context, community, member Address, reason string) error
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
	FindChannel(ctx context.Context, community Address, ref string) (Entity, error)
}

// TimeOuts is a Community that can keep one member from writing.
type TimeOuts interface {
	// TimeOut stops member from writing until the given time. The zero time lifts
	// a timeout.
	TimeOut(ctx context.Context, community, member Address, until time.Time, reason string) error
}

// CommunityHost is an optional capability of a Transport that joins several
// services. Each community is managed by the service it lives on.
type CommunityHost interface {
	// CommunityOf returns ErrNoCommunity when that service has none.
	CommunityOf(community Address) (Community, error)
}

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
