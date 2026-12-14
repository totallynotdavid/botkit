package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/totallynotdavid/botkit/messaging"
)

const settingsSchema = `
CREATE TABLE IF NOT EXISTS module_settings (
    community TEXT NOT NULL,
    module TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY (community, module, key)
);
`

// Settings keeps the values each community changes from the chat for one module.
// An unset one reads as "".
type Settings struct {
	db     *sql.DB
	module string
}

// OpenSettings returns the settings of the module called name.
func OpenSettings(ctx context.Context, host Host, name string) (*Settings, error) {
	_, err := host.Database.ExecContext(ctx, settingsSchema)
	if err != nil {
		return nil, fmt.Errorf("create settings table: %w", err)
	}

	return &Settings{db: host.Database, module: name}, nil
}

// Get returns the value of key in community.
func (s *Settings) Get(ctx context.Context, community messaging.Address, key string) (string, error) {
	var value string

	err := s.db.QueryRowContext(ctx, `SELECT value FROM module_settings WHERE community = ? AND module = ? AND key = ?`,
		community, s.module, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read %s %s of community %s: %w", s.module, key, community, err)
	}

	return value, nil
}

// Set changes the value of key in community. An empty value unsets it.
func (s *Settings) Set(ctx context.Context, community messaging.Address, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO module_settings (community, module, key, value) VALUES (?, ?, ?, ?)
		ON CONFLICT(community, module, key) DO UPDATE SET value = excluded.value`, community, s.module, key, value)
	if err != nil {
		return fmt.Errorf("save %s %s of community %s: %w", s.module, key, community, err)
	}

	return nil
}

// moveSettings gives the target the settings it has not set itself. A chat that
// leaves a community takes a copy. Neither keeps a channel that is now in the
// other one, where strangers would read what is sent to it.
func moveSettings(ctx context.Context, change *sql.Tx, move Move) error {
	_, err := change.ExecContext(ctx, `
		INSERT OR IGNORE INTO module_settings (community, module, key, value)
		SELECT :target, module, key, value FROM module_settings
		WHERE community = :source AND (:source = :chat OR value = :chat
			OR value NOT IN (SELECT chat FROM module_places));

		DELETE FROM module_settings WHERE community = :source AND (:source = :chat OR value = :chat)`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move settings: %w", err)
	}

	return nil
}

// SetChannel points key at the channel the user named.
func (s *Settings) SetChannel(ctx context.Context, req Request, key, ref string) error {
	channel, err := req.Channel(ctx, ref)
	if err != nil {
		return err
	}

	// moveSettings leaves this channel behind only if its community is known, and
	// nobody may ever have written a command in it.
	_, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO module_places (chat, community) VALUES (?, ?)`,
		channel.Address, req.Message.Community)
	if err != nil {
		return fmt.Errorf("save the community of %s: %w", channel.Address, err)
	}

	return s.Set(ctx, req.Message.Community, key, string(channel.Address))
}
