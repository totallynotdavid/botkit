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

	"github.com/risinghq/botkit/messaging"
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
	// Does is as in messaging.Duties.
	Does []messaging.Action
	// Hidden leaves the command out of the help.
	Hidden bool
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

// Router is a messaging.App that runs the command a message names. It reacts ✅
// when the command succeeds, ❌ when it fails, and 🚫 when the command refuses
// the sender. It stays silent about a command it does not have, since other bots
// in a chat may share the prefix. Who may run a command is for the command to
// check.
type Router struct {
	prefix   string
	commands map[string]Command
}

var (
	_ messaging.App           = (*Router)(nil)
	_ messaging.Selective     = (*Router)(nil)
	_ messaging.CommandLister = (*Router)(nil)
	_ messaging.DutyLister    = (*Router)(nil)
)

// NewRouter routes messages that start with prefix to cmds and to a help
// command it adds. It panics if two commands share a name, which is a
// programming error.
func NewRouter(prefix string, cmds ...Command) *Router {
	router := NewRouterWithoutHelp(prefix, cmds...)
	router.add(&help{prefix: prefix, listed: cmds, all: router.commands})

	return router
}

// NewRouterWithoutHelp is NewRouter for a bot that tells nobody about its
// commands.
func NewRouterWithoutHelp(prefix string, cmds ...Command) *Router {
	router := &Router{prefix: prefix, commands: make(map[string]Command, len(cmds)+1)}

	for _, cmd := range cmds {
		router.add(cmd)
	}

	return router
}

// Wants implements messaging.Selective. It takes the messages that name a
// command of the router.
func (r *Router) Wants(msg messaging.Message) bool {
	name, _ := r.parse(msg.Text)
	_, found := r.commands[name]

	return found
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
		})
	}

	return specs
}

// ListDuties implements messaging.DutyLister.
func (r *Router) ListDuties() messaging.Duties {
	var duties messaging.Duties

	for _, name := range slices.Sorted(maps.Keys(r.commands)) {
		info := r.commands[name].Info()
		if info.Scope == messaging.OnlyDirect {
			continue
		}

		duties.InCommunities = true
		duties.Does = append(duties.Does, info.Does...)
	}

	return duties
}

// Handle implements messaging.App. It ignores a message the router does not want.
func (r *Router) Handle(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	name, args := r.parse(msg.Text)

	cmd, found := r.commands[name]
	if !found {
		return nil
	}

	err := r.finish(ctx, chat, cmd.Run(ctx, msg, args, chat))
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

// parse splits "!name args" into its name and arguments. Text that names no
// command gives an empty name.
func (r *Router) parse(text string) (name, args string) {
	body, hasPrefix := strings.CutPrefix(strings.TrimSpace(text), r.prefix)
	body = strings.TrimSpace(body)

	if !hasPrefix || body == "" {
		return "", ""
	}

	end := strings.IndexFunc(body, unicode.IsSpace)
	if end < 0 {
		return body, ""
	}

	return body[:end], strings.TrimSpace(body[end:])
}

func (r *Router) reply(ctx context.Context, chat *messaging.Chat, reaction, text string) error {
	return errors.Join(chat.React(ctx, reaction), chat.Send(ctx, text))
}
