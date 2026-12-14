// Package command routes chat messages of the form "!name args" to commands.
package command

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	reactionOK     = "✅"
	reactionFailed = "❌"
	reactionDenied = "🚫"
)

// Info describes a command for the help listing and for a service's menu.
type Info struct {
	Description string
	Usage       string
	Examples    []string
	Scope       messaging.Scope
	// Params are the values a menu asks for. They are joined into args in this
	// order. Without them, the menu of a command whose Usage has arguments asks
	// for one text.
	Params []messaging.Param
	// Does is as in messaging.CommandSpec.
	Does []messaging.Action
}

// Command is one "!name" a user can run.
type Command interface {
	Name() string
	Info() Info
	// Run handles the command. args is the text after the name, trimmed but
	// otherwise as the user typed it. A returned *messaging.RefusalError is sent to the
	// user. Any other error makes the router react with ❌ and report the error
	// to the runtime.
	Run(ctx context.Context, m messaging.Message, args string, c *messaging.Chat) error
}

// ErrGroupWithoutID is returned by Handle for a group message that names no
// group, which cannot be checked against the registered groups.
var ErrGroupWithoutID = errors.New("group message without a group")

// Permissions decides whether a user may run a command. group is the group
// the command was sent in, or "" for a direct chat. *auth.Service satisfies
// it.
type Permissions interface {
	Authorize(ctx context.Context, user, group, command string) (auth.Decision, error)
}

// Everyone is the Permissions of a bot whose commands check the service's own
// permissions, or need none.
type Everyone struct{}

func (Everyone) Authorize(context.Context, string, string, string) (auth.Decision, error) {
	return auth.Allowed, nil
}

// Router is a messaging.App that runs the command a message names, after checking
// that its sender may and, in a group, that the group is registered. It reacts
// ✅ when the command succeeds, ❌ when it fails or does not exist, and 🚫,
// with the reason, when the sender is not allowed.
type Router struct {
	// IgnoreUnknown makes the router stay silent about a command it does not
	// have. Set it before use where other bots read the same chats, since they
	// may share the prefix.
	IgnoreUnknown bool

	prefix   string
	perms    Permissions
	commands map[string]Command
}

var (
	_ messaging.App           = (*Router)(nil)
	_ messaging.Selective     = (*Router)(nil)
	_ messaging.CommandLister = (*Router)(nil)
)

// NewRouter routes messages that start with prefix to cmds and to a help
// command it adds. It panics if two commands share a name, which is a
// programming error.
func NewRouter(prefix string, perms Permissions, cmds ...Command) *Router {
	router := &Router{prefix: prefix, perms: perms, commands: make(map[string]Command, len(cmds)+1)}

	for _, cmd := range cmds {
		router.add(cmd)
	}

	router.add(&help{prefix: prefix, listed: cmds, all: router.commands})

	return router
}

// Wants implements messaging.Selective. A message without the prefix is not for the
// router.
func (r *Router) Wants(msg messaging.Message) bool {
	name, _, ok := r.parse(msg.Text)
	if ok && r.IgnoreUnknown {
		_, ok = r.commands[name]
	}

	return ok
}

// ListCommands implements messaging.CommandLister.
func (r *Router) ListCommands() []messaging.CommandSpec {
	specs := make([]messaging.CommandSpec, 0, len(r.commands))

	for _, name := range slices.Sorted(maps.Keys(r.commands)) {
		info := r.commands[name].Info()
		typed := r.prefix + name

		params := info.Params
		if usage := strings.TrimSpace(strings.TrimPrefix(info.Usage, typed)); params == nil && usage != "" {
			params = []messaging.Param{{Name: "text", Description: usage}}
		}

		specs = append(specs, messaging.CommandSpec{
			Name: name, Description: info.Description, Typed: typed, Scope: info.Scope, Params: params,
			Does: info.Does,
		})
	}

	return specs
}

// Handle implements messaging.App. It ignores a message the router does not want.
func (r *Router) Handle(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	if !r.Wants(msg) {
		return nil
	}

	name, args, _ := r.parse(msg.Text)

	if auth.ValidateCommand(name) != nil {
		return r.unknown(ctx, chat, name)
	}

	group := ""
	if msg.Group {
		group = string(msg.Chat)
		if group == "" {
			return ErrGroupWithoutID
		}
	}

	decision, err := r.perms.Authorize(ctx, string(msg.User), group, name)
	if err != nil {
		return fmt.Errorf("check permission for %q: %w", name, err)
	}

	if decision != auth.Allowed {
		return r.reply(ctx, chat, reactionDenied, r.denial(decision, name, msg.Group))
	}

	cmd, found := r.commands[name]
	if !found {
		return r.unknown(ctx, chat, name)
	}

	err = r.finish(ctx, chat, cmd.Run(ctx, msg, args, chat))
	if err != nil {
		return fmt.Errorf("command %q: %w", name, err)
	}

	return nil
}

// finish answers a command that ended with result. It returns what the runtime
// must report.
func (r *Router) finish(ctx context.Context, chat *messaging.Chat, result error) error {
	if result == nil {
		return chat.React(ctx, reactionOK) //nolint:wrapcheck // Handle wraps it.
	}

	refusal, ok := errors.AsType[*messaging.RefusalError](result)
	if !ok {
		return errors.Join(result, chat.React(ctx, reactionFailed))
	}

	reaction := reactionFailed
	if refusal.Denied {
		reaction = reactionDenied
	}

	return r.reply(ctx, chat, reaction, refusal.Text)
}

func (r *Router) add(cmd Command) {
	if _, taken := r.commands[cmd.Name()]; taken {
		panic(fmt.Sprintf("command: %q registered twice", cmd.Name()))
	}

	r.commands[cmd.Name()] = cmd
}

// parse splits "!name args" into its name and arguments.
func (r *Router) parse(text string) (name, args string, ok bool) {
	body, hasPrefix := strings.CutPrefix(strings.TrimSpace(text), r.prefix)
	body = strings.TrimSpace(body)

	if !hasPrefix || body == "" {
		return "", "", false
	}

	end := strings.IndexFunc(body, unicode.IsSpace)
	if end < 0 {
		return body, "", true
	}

	return body[:end], strings.TrimSpace(body[end:]), true
}

// denial tells the sender why a command was refused.
func (r *Router) denial(decision auth.Decision, name string, inGroup bool) string {
	switch decision {
	case auth.UserNotRegistered:
		if inGroup {
			return "You must be a registered user to use commands in this group. Please contact an admin."
		}

		return "You must be a registered user to use commands. Please contact an admin."
	case auth.GroupNotRegistered:
		return "This group is not registered for bot usage. Please contact an admin."
	case auth.RankLacksCommand:
		return fmt.Sprintf("The command `%s%s` is not available for your rank.", r.prefix, name)
	case auth.Undecided, auth.Allowed:
	}

	return fmt.Sprintf("You do not have permission to use the `%s%s` command.", r.prefix, name)
}

func (r *Router) unknown(ctx context.Context, chat *messaging.Chat, name string) error {
	return r.reply(ctx, chat, reactionFailed,
		fmt.Sprintf("Command %#q not found. Use `%shelp` to see available commands.", r.prefix+name, r.prefix))
}

func (r *Router) reply(ctx context.Context, chat *messaging.Chat, reaction, text string) error {
	return errors.Join(chat.React(ctx, reaction), chat.Send(ctx, text))
}
