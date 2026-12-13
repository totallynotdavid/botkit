package module

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/command"
)

// maxText bounds what a community stores, so a message with it fits in one
// Discord message of 2000 characters.
const maxText = 1500

// Command is a command that works inside a community.
type Command struct {
	Name        string
	Description string
	// Usage and Examples start with the name and leave out the prefix.
	Usage    string
	Examples []string
	// Run handles one use. The user sees the outcome as command.Command says.
	Run func(ctx context.Context, req Request) error
}

// routed is a Command as the router runs it.
type routed struct {
	Command

	prefix string
}

func (c *routed) Name() string { return c.Command.Name }

func (c *routed) Info() command.Info {
	info := command.Info{Description: c.Description, Usage: c.prefix + c.Usage}
	for _, example := range c.Examples {
		info.Examples = append(info.Examples, c.prefix+example)
	}

	return info
}

func (c *routed) Run(ctx context.Context, msg bot.Message, args string, chat *bot.Chat) error {
	if msg.Community == "" {
		return bot.Refuse("That only works inside a server.")
	}

	server, err := chat.Community()
	if err != nil {
		return fmt.Errorf("reach the community: %w", err)
	}

	return c.Command.Run(ctx, Request{
		Message: msg, Args: args, Chat: chat, Server: server, Prefix: c.prefix, command: c.Command.Name,
	})
}

// Request is one use of a command inside a community.
type Request struct {
	Message bot.Message
	// Args is the text after the command's name.
	Args   string
	Chat   *bot.Chat
	Server bot.Community
	// Prefix starts a command, for a reply that names one.
	Prefix string

	command string
}

// Authorize refuses the request unless its author may do action to target.
func (r Request) Authorize(ctx context.Context, action bot.Action, target bot.Address) error {
	err := r.Server.Authorize(ctx, r.Message.Community, r.Message.User, action, target)
	if err != nil {
		return fmt.Errorf("authorize: %w", err)
	}

	return nil
}

// Member finds the member the user named.
func (r Request) Member(ctx context.Context, ref string) (bot.Entity, error) {
	member, err := r.Server.FindMember(ctx, r.Message.Community, ref)
	if err != nil {
		return bot.Entity{}, fmt.Errorf("find member: %w", err)
	}

	return member, nil
}

// Role finds the role the user named.
func (r Request) Role(ctx context.Context, ref string) (bot.Entity, error) {
	role, err := r.Server.FindRole(ctx, r.Message.Community, ref)
	if err != nil {
		return bot.Entity{}, fmt.Errorf("find role: %w", err)
	}

	return role, nil
}

// Channel finds the channel the user named.
func (r Request) Channel(ctx context.Context, ref string) (bot.Entity, error) {
	channel, err := r.Server.FindChannel(ctx, r.Message.Community, ref)
	if err != nil {
		return bot.Entity{}, fmt.Errorf("find channel: %w", err)
	}

	return channel, nil
}

// Reply writes in the chat the request came from.
func (r Request) Reply(ctx context.Context, format string, args ...any) error {
	err := r.Chat.Send(ctx, fmt.Sprintf(format, args...))
	if err != nil {
		return fmt.Errorf("reply: %w", err)
	}

	return nil
}

// Incomplete refuses a request that lacks an argument.
func (r Request) Incomplete() error {
	return bot.Refuse("Something is missing there. See `%shelp %s`.", r.Prefix, r.command)
}

// CutWord splits text at its first run of white space.
func CutWord(text string) (word, rest string) {
	text = strings.TrimSpace(text)

	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		return text, ""
	}

	return text[:end], strings.TrimSpace(text[end:])
}

// CheckLength refuses a text that is too long to store and send again.
func CheckLength(text string) error {
	if utf8.RuneCountInString(text) > maxText {
		return bot.Refuse("That text is too long. Keep it under %d characters.", maxText)
	}

	return nil
}
