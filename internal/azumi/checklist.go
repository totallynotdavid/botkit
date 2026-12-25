package azumi

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	checklistFeature = "checklist"

	// The model reads this much of the list with each question.
	shownOpen = 40
	shownDone = 5
)

const checklistGuide = `The checklist of this chat:
- Everyone in the chat shares it. You always see it, so read it out without a tool.
- Match what people say to an item by its meaning. When two items fit, ask which one.
- An item that someone finished is completed, not removed. Remove one that was a mistake or is not wanted any more.`

// checklist is the one list that each chat has.
type checklist struct{ store checklistStore }

func (c checklist) module() module.Module {
	return module.Module{
		Name: checklistFeature, About: "Keeps a checklist for each chat.",
		Guide: checklistGuide, Knows: c.known, Tools: c.tools(), OnDelete: deleteItems,
		Glance:  counts("Open checklist items", c.store.countOpen),
		Carries: []module.Cargo{{Title: "Checklist items", List: c.loads, Carry: carryItem}},
	}
}

func (c checklist) loads(ctx context.Context, chat messaging.Address) ([]module.Load, error) {
	items, err := c.store.all(ctx, chat)
	loads := make([]module.Load, 0, len(items))

	for _, one := range items {
		detail := "Open"
		if one.doneBy != "" {
			detail = "Done by " + one.doneBy
		}

		loads = append(loads, module.Load{ID: strconv.FormatInt(one.id, 10), Label: one.text, Detail: detail})
	}

	return loads, err
}

func (c checklist) tools() []module.Tool {
	type added struct {
		Items []string `about:"A short text for each"`
	}

	type completed struct {
		Numbers []int64 `about:"The numbers of the items"`
		Undo    bool    `about:"Set it to open the items again" optional:"true"`
	}

	type removed struct {
		Numbers []int64 `about:"The numbers of the items"            optional:"true"`
		Done    bool    `about:"Set it to remove all completed ones" optional:"true"`
	}

	return []module.Tool{{
		Name:        "add_tasks",
		Description: "Add items to the checklist of this chat.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked added) (string, error) {
			return c.add(ctx, req.Message.Chat, asked.Items)
		}),
	}, {
		Name:        "complete_tasks",
		Description: "Mark items of the checklist as done, or as open again.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked completed) (string, error) {
			if asked.Undo {
				return c.reopen(ctx, req.Message.Chat, asked.Numbers)
			}

			return c.complete(ctx, req.Message, asked.Numbers)
		}),
	}, {
		Name:        "remove_tasks",
		Description: "Remove items from the checklist: some by number, all that are done, or both.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked removed) (string, error) {
			return c.remove(ctx, req.Message.Chat, asked.Numbers, asked.Done)
		}),
	}}
}

// known is what the model reads of the list with each question.
func (c checklist) known(ctx context.Context, chat messaging.Address) (string, error) {
	open, err := c.store.open(ctx, chat)
	if err != nil {
		return "", err
	}

	done, err := c.store.done(ctx, chat, shownDone)
	if err != nil {
		return "", err
	}

	if len(open)+len(done) == 0 {
		return "The checklist of this chat is empty.", nil
	}

	lines := []string{"The checklist of this chat, each item with its number:"}

	for _, one := range open[:min(len(open), shownOpen)] {
		lines = append(lines, fmt.Sprintf("⬜ [%d] %s", one.id, one.text))
	}

	if hidden := len(open) - shownOpen; hidden > 0 {
		lines = append(lines, fmt.Sprintf("(and %d more open)", hidden))
	}

	for _, one := range done {
		lines = append(lines, fmt.Sprintf("✅ [%d] %s (done by %s)", one.id, one.text, one.doneBy))
	}

	return strings.Join(lines, "\n"), nil
}

func (c checklist) add(ctx context.Context, chat messaging.Address, texts []string) (string, error) {
	var wanted []string

	for _, text := range texts {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}

		err := module.CheckLength(text)
		if err != nil {
			return "", err
		}

		wanted = append(wanted, text)
	}

	if len(wanted) == 0 {
		return "", messaging.Refuse("There is nothing to add.")
	}

	added, err := c.store.add(ctx, chat, wanted)

	return "Added: " + named(added), err
}

func (c checklist) complete(ctx context.Context, msg messaging.Message, numbers []int64) (string, error) {
	done, err := c.store.complete(ctx, msg.Chat, numbers, module.Preview(msg.PushName), msg.Time)
	if err == nil && len(done) == 0 {
		return "", messaging.Refuse("None of these is an open item of this chat.")
	}

	return "Done: " + named(done), err
}

func (c checklist) reopen(ctx context.Context, chat messaging.Address, numbers []int64) (string, error) {
	opened, err := c.store.reopen(ctx, chat, numbers)
	if err == nil && len(opened) == 0 {
		return "", messaging.Refuse("None of these is a completed item of this chat.")
	}

	return "Open again: " + named(opened), err
}

func (c checklist) remove(ctx context.Context, chat messaging.Address, numbers []int64, isDone bool) (string, error) {
	removed, err := c.store.remove(ctx, chat, numbers, isDone)
	if err == nil && len(removed) == 0 {
		return "", messaging.Refuse("Nothing on the checklist of this chat matches.")
	}

	return "Removed: " + named(removed), err
}

func named(items []item) string {
	names := make([]string, 0, len(items))
	for _, one := range items {
		names = append(names, fmt.Sprintf("[%d] %s", one.id, one.text))
	}

	return strings.Join(names, "; ")
}
