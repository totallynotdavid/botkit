package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/flow"
	"github.com/totallynotdavid/botkit/messaging"
)

// hintWidth is the most runes of a user's last message that the list shows.
const hintWidth = 40

// handoffSubcommand lists the users the flow handed to a person, and clears a
// user once the person has taken over.
func handoffSubcommand() messaging.Subcommand {
	return messaging.Subcommand{
		Name:  "handoff",
		Usage: "list | clear <user>",
		Run:   runHandoff,
	}
}

func runHandoff(ctx context.Context, operator messaging.Operator, args []string) error {
	store, err := flow.NewStore(ctx, operator.Database)
	if err != nil {
		return fmt.Errorf("set up flow store: %w", err)
	}

	switch {
	case len(args) == 1 && args[0] == "list":
		return listHandoffs(ctx, store, operator)
	case len(args) == 2 && args[0] == "clear":
		return clearHandoff(ctx, store, operator, args[1])
	default:
		return fmt.Errorf("%w: want list or clear <user>", messaging.ErrUsage)
	}
}

func listHandoffs(ctx context.Context, store *flow.Store, operator messaging.Operator) error {
	handoffs, err := store.Handoffs(ctx)
	if err != nil {
		return fmt.Errorf("list hand-offs: %w", err)
	}

	rows := [][]string{{"USER", "NAME", "NODE", "SINCE", "LAST MESSAGE"}}
	for _, handoff := range handoffs {
		rows = append(rows, []string{
			string(handoff.User), handoff.Name, handoff.Node,
			handoff.Since.Format(time.DateTime), shorten(handoff.LastMessage),
		})
	}

	err = operator.Table(rows...)
	if err != nil {
		return fmt.Errorf("write hand-offs: %w", err)
	}

	return nil
}

func clearHandoff(ctx context.Context, store *flow.Store, operator messaging.Operator, operand string) error {
	user, err := operator.ParseUser(operand)
	if err != nil {
		return err //nolint:wrapcheck // it already says what is wrong with the operand.
	}

	err = store.ClearHandoff(ctx, user)
	if err != nil {
		return fmt.Errorf("clear hand-off: %w", err)
	}

	_, err = fmt.Fprintf(operator.Out, "cleared %s\n", user)
	if err != nil {
		return fmt.Errorf("write result: %w", err)
	}

	return nil
}

// shorten puts text on one line of at most hintWidth runes.
func shorten(text string) string {
	text = strings.Join(strings.Fields(text), " ")

	runes := []rune(text)
	if len(runes) <= hintWidth {
		return text
	}

	return string(runes[:hintWidth-1]) + "…"
}
