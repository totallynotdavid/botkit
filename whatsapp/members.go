package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/risinghq/botkit/messaging"
)

// keepMembers is how long the members of a community's groups are not read
// again. One command looks a member up several times, and WhatsApp refuses an
// account that asks this often.
const keepMembers = time.Minute

// roster remembers the members of the groups of each community.
type roster struct {
	mu   sync.Mutex
	read map[types.JID]memberList
	// joined holds who joined a group since the bot started, by the user part of
	// their JID.
	joined map[string]types.JID
}

type memberList struct {
	members []types.JID
	since   time.Time
}

// follow forgets the members when evt changed them.
func (r *roster) follow(evt any) {
	change, ok := evt.(*events.GroupInfo)
	if !ok || (len(change.Join) == 0 && len(change.Leave) == 0 && change.Link == nil && change.Unlink == nil) {
		return
	}

	r.forget()

	r.mu.Lock()
	defer r.mu.Unlock()

	for _, jid := range change.Leave {
		delete(r.joined, jid.User)
	}

	if r.joined == nil {
		r.joined = make(map[string]types.JID, len(change.Join))
	}

	for _, jid := range change.Join {
		r.joined[jid.User] = jid.ToNonAD()
	}
}

// newcomer returns the JID of somebody who joined a group, by its user part.
func (r *roster) newcomer(user string) (types.JID, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	jid, ok := r.joined[user]

	return jid, ok
}

func (r *roster) forget() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.read = nil
}

// linkedMembers returns everyone in the groups of community.
func (c *Client) linkedMembers(ctx context.Context, community types.JID) ([]types.JID, error) {
	c.roster.mu.Lock()
	defer c.roster.mu.Unlock()

	last, known := c.roster.read[community]
	if known && time.Since(last.since) < keepMembers {
		return last.members, nil
	}

	members, err := c.groups.GetLinkedGroupsParticipants(ctx, community)
	if err != nil {
		return nil, readError("the members of the groups of", community, err)
	}

	if c.roster.read == nil {
		c.roster.read = make(map[types.JID]memberList)
	}

	c.roster.read[community] = memberList{members: members, since: time.Now()}

	return members, nil
}

// readError turns WhatsApp's limit on questions into an answer for the user.
func readError(what string, group types.JID, err error) error {
	if errors.Is(err, whatsmeow.ErrIQRateOverLimit) {
		return messaging.Refuse("WhatsApp doesn't let me look that up right now. Try again in a minute.")
	}

	return fmt.Errorf("read %s %s: %w", what, group, err)
}

// matcher reports whether a member is the one looked for.
type matcher func(member *types.GroupParticipant) bool

// member returns the first member that matches, and false when nobody does.
// WhatsApp lists the admins of a community in the community itself, and some
// members only in its groups.
func (c *Client) member(
	ctx context.Context, info *types.GroupInfo, matches matcher,
) (*types.GroupParticipant, bool, error) {
	for i := range info.Participants {
		if matches(&info.Participants[i]) {
			return &info.Participants[i], true, nil
		}
	}

	if !info.IsParent {
		return nil, false, nil
	}

	linked, err := c.linkedMembers(ctx, info.JID)
	if err != nil {
		return nil, false, err
	}

	for _, jid := range linked {
		member := &types.GroupParticipant{JID: jid}
		if matches(member) {
			return member, true, nil
		}
	}

	return nil, false, nil
}

// named matches the member a person means by ref: a mention, a phone number or
// a JID. WhatsApp may list a member by LID alone, so their number is looked up.
func (c *Client) named(ctx context.Context, ref string) matcher {
	wanted := strings.TrimLeft(ref, "@+")

	return func(member *types.GroupParticipant) bool {
		if wanted == "" {
			return false
		}

		user := string(c.memberUser(ctx, member))
		number, _, _ := strings.Cut(user, "@")

		return wanted == user || wanted == number || isJID(wanted, member.JID) || isJID(wanted, member.LID)
	}
}

func isJID(wanted string, jid types.JID) bool {
	return wanted == jid.User || wanted == jid.ToNonAD().String()
}

// sender matches the member whose messages carry user as Message.User.
func (c *Client) sender(ctx context.Context, user messaging.Address) matcher {
	return func(member *types.GroupParticipant) bool {
		return user != "" && (c.memberUser(ctx, member) == user || address(member.LID) == user)
	}
}

// admin reports whether user is an admin of info.
func (c *Client) admin(ctx context.Context, info *types.GroupInfo, user messaging.Address) bool {
	matches := c.sender(ctx, user)

	for i := range info.Participants {
		member := &info.Participants[i]
		if isAdmin(member) && matches(member) {
			return true
		}
	}

	return false
}
