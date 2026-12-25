package module

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/risinghq/botkit/messaging"
)

// brief is what a module tells an AI beside its tools.
type brief struct {
	guide string
	knows func(ctx context.Context, chat messaging.Address) (string, error)
	tools []Tool

	isOn   gate
	within *reach
}

// reach is where an AI has a module: the chats that it serves, of those that the
// module around it does. Nil is every chat.
type reach struct {
	serves func(ctx context.Context, chat messaging.Address) (bool, error)
	around *reach
}

// narrowed is the reach of a module within r. It is r itself for one that serves
// every chat.
func (r *reach) narrowed(serves func(ctx context.Context, chat messaging.Address) (bool, error)) *reach {
	if serves == nil {
		return r
	}

	return &reach{serves: serves, around: r}
}

func (r *reach) has(ctx context.Context, chat messaging.Address) (bool, error) {
	if r == nil {
		return true, nil
	}

	served, err := r.around.has(ctx, chat)
	if err != nil || !served {
		return false, err
	}

	served, err = r.serves(ctx, chat)
	if err != nil {
		return false, fmt.Errorf("find out whether a module serves a chat: %w", err)
	}

	return served, nil
}

// In is the toolbox for an answer in chat, without the modules that do not serve
// it. Take it again for each answer.
func (t Toolbox) In(ctx context.Context, chat messaging.Address) (Toolbox, error) {
	// Modules share a reach with their parts, so each is asked once.
	served := map[*reach]bool{}

	var failures []error

	serves := func(within *reach) bool {
		has, asked := served[within]
		if !asked {
			var err error

			has, err = within.has(ctx, chat)
			failures = append(failures, err)
			served[within] = has
		}

		return has
	}

	t.tools = slices.DeleteFunc(slices.Clone(t.tools), func(tool Tool) bool { return !serves(tool.within) })
	t.briefs = slices.DeleteFunc(slices.Clone(t.briefs), func(one brief) bool { return !serves(one.within) })

	return t, errors.Join(failures...)
}

// Guides are what the modules tell the AI about their tools, for those that it
// can use now.
func (t Toolbox) Guides() []string {
	var guides []string

	for _, one := range t.briefs {
		usable := len(one.tools) == 0 || slices.ContainsFunc(one.tools, func(tool Tool) bool { return t.Has(tool.Name) })
		if one.guide != "" && one.isOn() && usable {
			guides = append(guides, one.guide)
		}
	}

	return guides
}

// Known is what the modules know that matters in chat, with an empty line between
// two of them.
func (t Toolbox) Known(ctx context.Context, chat messaging.Address) (string, error) {
	var known []string

	for _, one := range t.briefs {
		if one.knows == nil || !one.isOn() {
			continue
		}

		text, err := one.knows(ctx, chat)
		if err != nil {
			return "", err
		}

		if text != "" {
			known = append(known, text)
		}
	}

	return strings.Join(known, "\n\n"), nil
}
