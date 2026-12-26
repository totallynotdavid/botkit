package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/features/assistant/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// The model reads the whole list with each question.
	maxItems = 50
	maxItem  = 200

	markDone   = "done"
	markOpen   = "not done"
	removeItem = "remove"
)

func itemText(one tables.Item) string {
	if one.Done {
		return "✅ " + one.Text
	}

	return "⬜ " + one.Text
}

// checklist is the one list that each chat has.
type checklist struct {
	store *tables.Store
}

func (c checklist) tools() []module.Tool {
	type added struct {
		Items []string `about:"A short text for each"`
	}

	type chosen struct {
		Numbers []int64 `about:"The numbers of the items"`
		Change  string  `choices:"done,not done,remove"`
	}

	return []module.Tool{{
		Name:        "add_to_list",
		Description: "Add items to the list of this chat, such as what to buy or to do, when someone asks for that.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked added) (string, error) {
			return "Added.", c.add(ctx, req.Message.Chat, asked.Items)
		}),
	}, {
		Name: "change_list",
		Description: "Change items of the list of this chat, when someone says that they are done, " +
			"are not done after all, or have to go.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked chosen) (string, error) {
			return "Changed.", c.change(ctx, req.Message.Chat, asked.Numbers, asked.Change)
		}),
	}}
}

// add saves all texts or none.
func (c checklist) add(ctx context.Context, chat messaging.Address, texts []string) error {
	if len(texts) == 0 {
		return messaging.Refuse("There is nothing to add.")
	}

	for index, one := range texts {
		texts[index] = strings.Join(strings.Fields(one), " ")

		if texts[index] == "" {
			return messaging.Refuse("An item is empty.")
		}

		if utf8.RuneCountInString(texts[index]) > maxItem {
			return messaging.Refuse("An item is too long. It has up to %d characters.", maxItem)
		}
	}

	all, err := json.Marshal(texts)
	if err != nil {
		return fmt.Errorf("write the items: %w", err)
	}

	added, err := c.store.AddItems(ctx, tables.AddItemsParams{Chat: chat, Texts: string(all), Most: maxItems})
	if err != nil {
		return err
	}

	if added == 0 {
		return messaging.Refuse("A list has up to %d items. Some have to be removed first.", maxItems)
	}

	return nil
}

func (c checklist) change(ctx context.Context, chat messaging.Address, numbers []int64, kind string) error {
	all, err := json.Marshal(numbers)
	if err != nil {
		return fmt.Errorf("write the numbers: %w", err)
	}

	var changed int64

	if kind == removeItem {
		changed, err = c.store.RemoveItems(ctx, tables.RemoveItemsParams{Chat: chat, Numbers: string(all)})
	} else {
		changed, err = c.store.MarkItems(ctx, tables.MarkItemsParams{Chat: chat, Numbers: string(all), Done: kind == markDone})
	}

	if err != nil {
		return err
	}

	if changed == 0 {
		return messaging.Refuse("The list has no items with those numbers.")
	}

	return nil
}
