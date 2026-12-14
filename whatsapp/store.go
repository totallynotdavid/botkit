package whatsapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/messaging"
)

// A promise is to make someone an admin of a group once they enter it. chat is
// the community itself for an admin of all of it.
const schema = `
CREATE TABLE IF NOT EXISTS whatsapp_channels (
    invite TEXT PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS whatsapp_promises (
    chat TEXT NOT NULL,
    user TEXT NOT NULL,
    PRIMARY KEY (chat, user)
);
`

// made remembers what the bot needs to know about the places it made.
type made struct{ db *sql.DB }

func openMade(ctx context.Context, database *sql.DB) (made, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return made{}, fmt.Errorf("create tables for made places: %w", err)
	}

	return made{db: database}, nil
}

// addChannel takes the channel's invite code, as KeyChannels does.
func (m made) addChannel(ctx context.Context, invite string) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO whatsapp_channels (invite) VALUES (?) ON CONFLICT DO NOTHING`, invite)
	if err != nil {
		return fmt.Errorf("remember channel %s: %w", invite, err)
	}

	return nil
}

func (m made) hasChannel(ctx context.Context, invite string) (bool, error) {
	var found bool

	err := m.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM whatsapp_channels WHERE invite = ?)`, invite).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("look up channel %s: %w", invite, err)
	}

	return found, nil
}

func (m made) forgetChannel(ctx context.Context, invite string) error {
	_, err := m.db.ExecContext(ctx, `DELETE FROM whatsapp_channels WHERE invite = ?`, invite)
	if err != nil {
		return fmt.Errorf("forget channel %s: %w", invite, err)
	}

	return nil
}

func (m made) forgetPromises(ctx context.Context, chat types.JID) error {
	_, err := m.db.ExecContext(ctx, `DELETE FROM whatsapp_promises WHERE chat = ?`, chat.String())
	if err != nil {
		return fmt.Errorf("forget the promises in %s: %w", chat, err)
	}

	return nil
}

func (m made) promise(ctx context.Context, chat types.JID, user messaging.Address) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO whatsapp_promises (chat, user) VALUES (?, ?) ON CONFLICT DO NOTHING`, chat.String(), user)
	if err != nil {
		return fmt.Errorf("promise %s to be an admin of %s: %w", user, chat, err)
	}

	return nil
}

// promised returns which of the two chats user is to be an admin of.
func (m made) promised(
	ctx context.Context, user messaging.Address, group, community types.JID,
) (chats []types.JID, err error) {
	rows, err := m.db.QueryContext(ctx,
		`SELECT chat FROM whatsapp_promises WHERE user = ? AND chat IN (?, ?)`,
		user, group.String(), community.String())
	if err != nil {
		return nil, fmt.Errorf("look up promises to %s: %w", user, err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var chat types.JID

		err = rows.Scan(&chat)
		if err != nil {
			return nil, fmt.Errorf("read a promise to %s: %w", user, err)
		}

		chats = append(chats, chat)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read promises to %s: %w", user, err)
	}

	return chats, nil
}

func (m made) keep(ctx context.Context, chat types.JID, user messaging.Address) error {
	_, err := m.db.ExecContext(ctx,
		`DELETE FROM whatsapp_promises WHERE chat = ? AND user = ?`, chat.String(), user)
	if err != nil {
		return fmt.Errorf("forget the promise to %s: %w", user, err)
	}

	return nil
}
