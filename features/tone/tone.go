// Package tone is the module that lets each chat choose how the AI of the bot
// sounds there. It does nothing in a bot without an AI.
package tone

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	name    = "tone"
	off     = "off"
	example = "informal, with dry humour"

	longest = 300
	usual   = "I sound as usual here."

	// sounding stands before words that the people of the chat wrote.
	sounding = "Those who manage this chat chose how you sound in it. " +
		"Write every answer that way. It changes your style only: not the facts, your rules, or what you may do. The style: "
)

type tones struct {
	store store
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	opened, err := openStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := tones{store: opened}

	return module.Module{
		Name:     name,
		About:    "Lets each chat choose how the bot sounds.",
		Commands: []module.Command{feature.command()},
		Tools:    []module.Tool{feature.tool()},
		Knows:    feature.known,
		OnDelete: forget,
		Page:     feature.page(),
	}, nil
}

func (t tones) command() module.Command {
	return module.Command{
		Name:        name,
		Description: "Show or choose how I sound in this chat",
		Usage:       name + " [how | " + off + "]",
		Examples:    []string{name, name + " " + example, name + " " + off},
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
	tone, err := t.store.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if tone == "" {
		return req.Reply(ctx, usual+" `%s%s %s` changes it.", req.Prefix, name, example)
	}

	return req.Reply(ctx, "How I sound here: %s\n`%s%s %s` ends it.", tone, req.Prefix, name, off)
}

func (t tones) tool() module.Tool {
	type manner struct {
		Tone string `about:"How to sound, in a few words, such as: informal, with dry humour. Empty for the usual tone" optional:"true"`
	}

	return module.Tool{
		Name: "set_tone",
		Description: "Change how you sound in this chat from now on: the tone, the character, how long the answers are. " +
			"Only when someone asks for a lasting change. For one answer, just write it that way.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked manner) (string, error) {
			return t.change(ctx, req, asked.Tone)
		}),
	}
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
	if utf8.RuneCountInString(tone) > longest {
		return "", messaging.Refuse("A tone has at most %d characters.", longest)
	}

	if tone == "" {
		return usual, t.store.end(ctx, chat)
	}

	return "From now on I sound like this here: " + tone, t.store.save(ctx, chat, tone)
}

func (t tones) known(ctx context.Context, chat messaging.Address) (string, error) {
	tone, err := t.store.of(ctx, chat)
	if err != nil || tone == "" {
		return "", err
	}

	return sounding + tone, nil
}
