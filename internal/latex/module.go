package latex

import (
	"context"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/internal/latex/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// Module renders equations with the latex command and greets the people who
// say hello in a direct chat or send the start or menu command anywhere.
func Module(cfg Config) module.New {
	return func(ctx context.Context, host module.Host) (module.Module, error) {
		renderer, err := newRenderer(cfg)
		if err != nil {
			return module.Module{}, fmt.Errorf("set up latex: %w", err)
		}

		_, err = host.Database.ExecContext(ctx, schema)
		if err != nil {
			return module.Module{}, errors.Join(fmt.Errorf("create latex user state: %w", err), renderer.close())
		}

		greeter := greeter{prefix: host.Prefix, queries: tables.New(host.Database)}

		return module.Module{
			Name:      "latex",
			About:     "Draws formulas and documents written in LaTeX or Typst.",
			Commands:  []module.Command{renderer.command()},
			OnMessage: greeter.greet,
			Wants:     greeter.wants,
			Close:     renderer.close,
		}, nil
	}
}

type greeter struct {
	prefix  string
	queries *tables.Queries
}

// wants reports whether msg is a greeting. A greeting word in a group is
// people talking to each other, so only the start and menu commands count there.
func (g greeter) wants(msg messaging.Message) bool {
	text := strings.ToLower(strings.TrimSpace(msg.Text))
	if text == g.prefix+"start" || text == g.prefix+"menu" {
		return true
	}

	return !msg.Group && isGreeting(text)
}

// greet welcomes the sender. The module host offers it every message that is no
// command, and the start and menu commands are unknown to the router.
func (g greeter) greet(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	if !g.wants(msg) {
		return nil
	}

	first, err := g.firstVisit(ctx, msg.User)
	if err != nil {
		return err
	}

	err = chat.React(ctx, "👋")
	if err != nil {
		return fmt.Errorf("welcome reaction: %w", err)
	}

	err = chat.Send(ctx, g.welcome(first))
	if err != nil {
		return fmt.Errorf("welcome: %w", err)
	}

	return nil
}

func (g greeter) welcome(first bool) string {
	use := "`" + g.prefix + "latex <equation>`"
	help := "`" + g.prefix + "help`"

	if !first {
		return "Welcome back! ✨ Use " + use + " to render math, or " + help + " to see the menu."
	}

	return "Hi! I’m *Tinta*, your friendly math sidekick. ✨\n\n" +
		"Send " + use + " and I’ll turn it into a crisp PNG.\n" +
		"Try `" + g.prefix + "latex \\frac{a}{b}` or " + help + " for the full menu.\n\n" +
		"I’ll keep my replies short and react ✅ when a command works."
}

// firstVisit records the user's first visit and reports whether this call made it.
// The primary key and DO NOTHING let at most one of several concurrent
// greetings see true. The state lives only in the database, so every process
// sharing it agrees.
func (g greeter) firstVisit(ctx context.Context, user messaging.Address) (bool, error) {
	created, err := g.queries.AddVisitor(ctx, user)
	if err != nil {
		return false, fmt.Errorf("save first visit of %s: %w", user, err)
	}

	return created == 1, nil
}

func isGreeting(text string) bool {
	switch text {
	case "hi", "hello", "hey", "hola", "buenas", "buenos días", "buenas tardes", "buenas noches":
		return true
	default:
		return false
	}
}
