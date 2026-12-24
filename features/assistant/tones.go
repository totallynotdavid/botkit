package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	maxTone   = 300
	usualTone = "I sound as usual here."
)

const tonesSchema = `
CREATE TABLE IF NOT EXISTS assistant_tones (
    chat TEXT PRIMARY KEY,
    tone TEXT NOT NULL
);
`

// tones keep how the bot sounds in each chat.
type tones struct {
	database *sql.DB
}

// of is the tone of chat, or empty for the usual one.
func (t tones) of(ctx context.Context, chat messaging.Address) (string, error) {
	var tone string

	err := t.database.QueryRowContext(ctx, `SELECT tone FROM assistant_tones WHERE chat = ?`, chat).Scan(&tone)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read the tone of a chat: %w", err)
	}

	return tone, nil
}

func (t tones) command() module.Command {
	return module.Command{
		Name:        toneName,
		Description: "Show or choose how I sound in this chat",
		Usage:       "tone [how | " + off + "]",
		Examples:    []string{toneName, "tone informal, with dry humour", "tone " + off},
		Place:       module.InBoth,
		Run:         t.run,
	}
}

func (t tones) run(ctx context.Context, req module.Request) error {
	if req.Args == "" {
		return t.show(ctx, req)
	}

	wanted := req.Args
	if strings.EqualFold(wanted, off) {
		wanted = ""
	}

	said, err := t.change(ctx, req, wanted)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "%s", said)
}

func (t tones) show(ctx context.Context, req module.Request) error {
	tone, err := t.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if tone == "" {
		return req.Reply(ctx, usualTone+" `%stone informal, with dry humour` changes it.", req.Prefix)
	}

	return req.Reply(ctx, "How I sound here: %s\n`%stone %s` ends it.", tone, req.Prefix, off)
}

func (t tones) tools() []module.Tool {
	type manner struct {
		Tone string `about:"How to sound, in a few words, such as: informal, with dry humour. Empty for the usual tone" optional:"true"`
	}

	return []module.Tool{{
		Name: "set_tone",
		Description: "Change how you sound in this chat from now on: the tone, the character, how long the answers are. " +
			"Only when someone asks for a lasting change. For one answer, just write it that way.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked manner) (string, error) {
			return t.change(ctx, req, asked.Tone)
		}),
	}}
}

// change is for everyone in the chat, so in a group it takes someone who manages it.
func (t tones) change(ctx context.Context, req module.Request, tone string) (string, error) {
	if req.Message.Group {
		err := req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return "", err
		}
	}

	return t.set(ctx, req.Message.Chat, tone)
}

// set makes tone the one of chat, or ends it when tone is empty.
func (t tones) set(ctx context.Context, chat messaging.Address, tone string) (string, error) {
	tone = strings.Join(strings.Fields(tone), " ")
	if utf8.RuneCountInString(tone) > maxTone {
		return "", messaging.Refuse("A tone has at most %d characters.", maxTone)
	}

	if tone == "" {
		_, err := module.Change(ctx, t.database, `DELETE FROM assistant_tones WHERE chat = ?`, chat)

		return usualTone, err
	}

	_, err := module.Change(ctx, t.database, `INSERT OR REPLACE INTO assistant_tones (chat, tone) VALUES (?, ?)`, chat, tone)

	return "From now on I sound like this here: " + tone, err
}
