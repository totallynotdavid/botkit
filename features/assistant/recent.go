package assistant

import (
	"slices"
	"sync"
	"time"

	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
)

const (
	// maxRecent is how many messages of a chat the bot holds to join in.
	maxRecent = unasked.MaxFewest
	// recentFor is how long it holds each.
	recentFor = 2 * time.Hour
)

// recent holds the last messages of the chats where the bot joins in, oldest
// first. It is only memory: a bot that starts again reads along from there.
type recent struct {
	mu    sync.Mutex
	chats map[messaging.Address][]line
}

func newRecent() *recent { return &recent{chats: map[messaging.Address][]line{}} }

func (r *recent) add(chat messaging.Address, heard line) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.chats[chat] = append(r.chats[chat], heard)
	r.chats[chat] = r.chats[chat][max(0, len(r.chats[chat])-maxRecent):]
}

// state lets go of the old messages of chat. It returns how many are left, and
// when the last one came.
func (r *recent) state(chat messaging.Address, now time.Time) (count int, newest time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	lines := slices.DeleteFunc(r.chats[chat], func(one line) bool { return now.Sub(one.at) > recentFor })
	if len(lines) == 0 {
		delete(r.chats, chat)

		return 0, time.Time{}
	}

	r.chats[chat] = lines

	return len(lines), lines[len(lines)-1].at
}

// take returns the messages of chat and lets go of them.
func (r *recent) take(chat messaging.Address) transcript {
	r.mu.Lock()
	defer r.mu.Unlock()

	lines := r.chats[chat]
	delete(r.chats, chat)

	slices.Reverse(lines)

	return transcript{lines: lines}
}
