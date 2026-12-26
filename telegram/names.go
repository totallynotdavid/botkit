package telegram

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/go-telegram/bot/models"

	"github.com/risinghq/botkit/telegram/internal/tables"
)

// names remembers who has each username. Telegram tells a bot the ID of a
// person who writes, and never the ID behind an "@username" in a message.
type names struct {
	queries *tables.Queries

	mu sync.Mutex
	// known holds what was already saved, by user ID.
	known map[int64]string
}

// learn saves the username of user, and forgets the one they had before.
func (n *names) learn(ctx context.Context, user *models.User) error {
	if user == nil || user.IsBot {
		return nil
	}

	username := strings.ToLower(user.Username)

	n.mu.Lock()
	defer n.mu.Unlock()

	if saved, ok := n.known[user.ID]; ok && saved == username {
		return nil
	}

	err := n.queries.RemoveOldUsernames(ctx, tables.RemoveOldUsernamesParams{UserID: user.ID, Username: username})
	if err != nil {
		return fmt.Errorf("forget the old username of %d: %w", user.ID, err)
	}

	if username != "" {
		err = n.queries.SetUsername(ctx, tables.SetUsernameParams{Username: username, UserID: user.ID})
		if err != nil {
			return fmt.Errorf("save the username of %d: %w", user.ID, err)
		}
	}

	n.known[user.ID] = username

	return nil
}

// find returns the ID of the user called username, or 0 when the bot has not
// seen them.
func (n *names) find(ctx context.Context, username string) (int64, error) {
	user, err := n.queries.UserCalled(ctx, strings.ToLower(username))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("look up @%s: %w", username, err)
	}

	return user, nil
}
