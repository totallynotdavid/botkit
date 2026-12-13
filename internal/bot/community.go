package bot

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNoCommunity is returned by Chat.Community when the bot's service has no
// communities the bot can manage.
var ErrNoCommunity = errors.New("the transport cannot manage a community")

// Community is an optional Transport capability: a service whose groups have
// members with roles and several channels, such as a Discord server. The app
// reaches it with Chat.Community.
//
// An error for the user to read, such as an unknown role or a missing
// permission, is a *RefusalError.
type Community interface {
	// FindMember, FindRole and FindChannel turn what a user typed, a mention or
	// an ID, into an entity of community. A role may also be given by name.
	FindMember(ctx context.Context, community Address, ref string) (Entity, error)
	FindRole(ctx context.Context, community Address, ref string) (Entity, error)
	FindChannel(ctx context.Context, community Address, ref string) (Entity, error)
	// Authorize refuses action unless the service's own permissions let both
	// actor and the bot do it to target, which is the member or role that action
	// names and "" for ManageCommunity.
	Authorize(ctx context.Context, community, actor Address, action Action, target Address) error
	GiveRole(ctx context.Context, community, member, role Address) error
	TakeRole(ctx context.Context, community, member, role Address) error
	// TimeOut stops member from writing until the given time. The zero time lifts
	// a timeout.
	TimeOut(ctx context.Context, community, member Address, until time.Time, reason string) error
	Kick(ctx context.Context, community, member Address, reason string) error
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
