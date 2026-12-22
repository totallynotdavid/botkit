package telegram

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/go-telegram/bot/models"
)

// names remembers who has each username. Telegram tells a bot the ID of a
// person who writes, and never the ID behind an "@username" in a message.
type names struct {
	database *sql.DB

	mu sync.Mutex
	// known holds what was already saved, by user ID.
	known map[int64]string
}

func openNames(ctx context.Context, database *sql.DB) (*names, error) {
	_, err := database.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS telegram_usernames (
		username TEXT PRIMARY KEY,
		user_id  INTEGER NOT NULL
	) STRICT`)
	if err != nil {
		return nil, fmt.Errorf("create the table of usernames: %w", err)
	}

	return &names{database: database, known: map[int64]string{}}, nil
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

	_, err := n.database.ExecContext(ctx,
		`DELETE FROM telegram_usernames WHERE user_id = ? AND username <> ?`, user.ID, username)
	if err != nil {
		return fmt.Errorf("forget the old username of %d: %w", user.ID, err)
	}

	if username != "" {
		_, err = n.database.ExecContext(ctx,
			`INSERT INTO telegram_usernames (username, user_id) VALUES (?, ?)
			ON CONFLICT (username) DO UPDATE SET user_id = excluded.user_id`, username, user.ID)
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
	var user int64

	err := n.database.QueryRowContext(ctx,
		`SELECT user_id FROM telegram_usernames WHERE username = ?`, strings.ToLower(username)).Scan(&user)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("look up @%s: %w", username, err)
	}

	return user, nil
}
