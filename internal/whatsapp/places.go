package whatsapp

import (
	"context"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/totallynotdavid/botkit/messaging"
)

const (
	// readTimeout bounds how long a message waits for the list of groups.
	readTimeout = 15 * time.Second
	// readPause is how long a failed read is not repeated, because WhatsApp
	// limits how often an account asks.
	readPause = 30 * time.Second
)

// place is where a group sits.
type place struct {
	// community is the WhatsApp community of the group, or the group itself when
	// it is in none.
	community types.JID
	// parent is set on the community itself, where nobody writes.
	parent bool
	// announcements is set on the group only a community's admins write in. Every
	// member of the community is in it.
	announcements bool
}

// places remembers where each of the account's groups sits. WhatsApp does not
// say it with a message.
type places struct {
	mu     sync.Mutex
	known  map[types.JID]place
	stale  bool
	paused time.Time
}

// follow marks the places as outdated when evt may have changed them.
func (p *places) follow(evt any) {
	switch typed := evt.(type) {
	case *events.Connected, *events.JoinedGroup:
	case *events.GroupInfo:
		if typed.Link == nil && typed.Unlink == nil {
			return
		}
	default:
		return
	}

	p.outdate()
}

func (p *places) outdate() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.stale = true
}

// place returns where group sits. When WhatsApp does not answer it returns the
// last known place, and reports false when there is none.
func (c *Client) place(ctx context.Context, group types.JID) (place, bool) {
	c.places.mu.Lock()
	defer c.places.mu.Unlock()

	found, known := c.places.known[group]
	if (known && !c.places.stale) || time.Now().Before(c.places.paused) {
		return found, known
	}

	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	joined, err := c.groups.GetJoinedGroups(ctx)
	if err != nil {
		c.places.paused = time.Now().Add(readPause)
		c.log.WarnContext(ctx, "read which community a group is in", "group", group, "error", err)

		return found, known
	}

	c.places.known = make(map[types.JID]place, len(joined)+1)
	c.places.stale = false
	// WhatsApp may leave out a group the account just left.
	c.places.known[group] = place{community: group}

	for _, info := range joined {
		at := place{community: info.JID, parent: info.IsParent, announcements: info.IsDefaultSubGroup}
		if !info.LinkedParentJID.IsEmpty() {
			at.community = info.LinkedParentJID
		}

		c.places.known[info.JID] = at
	}

	return c.places.known[group], true
}

// announcements returns the announcement group of community, and false while
// WhatsApp has not named it.
func (c *Client) announcements(ctx context.Context, community types.JID) (types.JID, bool) {
	// This reads the groups again if they may have changed.
	c.place(ctx, community)

	c.places.mu.Lock()
	defer c.places.mu.Unlock()

	for group, at := range c.places.known {
		if at.announcements && at.community == community {
			return group, true
		}
	}

	return types.JID{}, false
}

// community is the messaging.Message Community of what is written in chat. It is ""
// while WhatsApp has not said where the group sits, so that nothing is filed
// under the wrong community.
func (c *Client) community(ctx context.Context, chat messaging.Address) messaging.Address {
	jid, err := types.ParseJID(string(chat))
	if err != nil || jid.Server != types.GroupServer {
		return ""
	}

	at, _ := c.place(ctx, jid)

	return address(at.community)
}
