package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module/internal/tables"
)

// Settings keeps the values each community changes from the chat for one module.
// An unset one reads as "".
type Settings struct {
	queries *tables.Queries
	module  string
}

// OpenSettings returns the settings of the module called name.
func OpenSettings(ctx context.Context, host Host, name string) (*Settings, error) {
	queries, err := openTables(ctx, host.Database)
	if err != nil {
		return nil, err
	}

	return &Settings{queries: queries, module: name}, nil
}

// Get returns the value of key in community.
func (s *Settings) Get(ctx context.Context, community messaging.Address, key string) (string, error) {
	value, err := s.queries.Setting(ctx, tables.SettingParams{Community: community, Module: s.module, Key: key})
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
	err := s.queries.SetSetting(ctx, tables.SetSettingParams{Community: community, Module: s.module, Key: key, Value: value})
	if err != nil {
		return fmt.Errorf("save %s %s of community %s: %w", s.module, key, community, err)
	}

	return nil
}

// moveSettings gives the target the settings it has not set itself. A chat that
// leaves a community takes a copy. Neither keeps a channel that is now in the
// other one, where strangers would read what is sent to it.
func moveSettings(ctx context.Context, queries *tables.Queries, move Move) error {
	err := queries.CopySettings(ctx, tables.CopySettingsParams{
		Target: string(move.To), Source: move.From, Chat: string(move.Chat),
	})
	if err != nil {
		return fmt.Errorf("copy settings: %w", err)
	}

	err = queries.RemoveMovedSettings(ctx, tables.RemoveMovedSettingsParams{Source: move.From, Chat: string(move.Chat)})
	if err != nil {
		return fmt.Errorf("remove the settings that moved: %w", err)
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
	err = s.queries.AddPlace(ctx, tables.AddPlaceParams{Chat: channel.Address, Community: req.Message.Community})
	if err != nil {
		return fmt.Errorf("save the community of %s: %w", channel.Address, err)
	}

	return s.Set(ctx, req.Message.Community, key, string(channel.Address))
}
