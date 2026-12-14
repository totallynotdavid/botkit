package discord

import (
	"sync"

	"github.com/disgoorg/snowflake/v2"
)

// maxReactions bounds the messages whose reaction the client remembers. A bot
// changes its reaction while it handles the message, so old ones are not needed.
const maxReactions = 256

// reactions remembers the emoji the bot last set on recent messages.
type reactions struct {
	mu     sync.Mutex
	emojis map[snowflake.ID]string
	// order holds the keys of emojis, oldest first.
	order []snowflake.ID
}

func (r *reactions) get(message snowflake.ID) string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.emojis[message]
}

func (r *reactions) set(message snowflake.ID, emoji string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.emojis == nil {
		r.emojis = map[snowflake.ID]string{}
	}

	_, known := r.emojis[message]
	r.emojis[message] = emoji

	if known {
		return
	}

	r.order = append(r.order, message)
	if len(r.order) > maxReactions {
		delete(r.emojis, r.order[0])
		r.order = r.order[1:]
	}
}
