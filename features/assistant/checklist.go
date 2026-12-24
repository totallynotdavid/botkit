package assistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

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

const checklistSchema = `
CREATE TABLE IF NOT EXISTS assistant_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    done INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS assistant_items_chat ON assistant_items (chat);
`

type item struct {
	id   int64
	chat messaging.Address
	text string
	done bool
}

func (i item) String() string {
	if i.done {
		return "✅ " + i.text
	}

	return "⬜ " + i.text
}

// checklist is the one list that each chat has.
type checklist struct {
	database *sql.DB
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

func (c checklist) of(ctx context.Context, chat messaging.Address) ([]item, error) {
	return c.query(ctx, selectItems+`WHERE chat = ? ORDER BY id`, chat)
}

const selectItems = `SELECT id, chat, text, done FROM assistant_items `

func (c checklist) query(ctx context.Context, query string, args ...any) ([]item, error) {
	rows, err := c.database.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read the list: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var items []item

	for rows.Next() {
		var one item

		err := rows.Scan(&one.id, &one.chat, &one.text, &one.done)
		if err != nil {
			return nil, fmt.Errorf("read an item: %w", err)
		}

		items = append(items, one)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the list: %w", err)
	}

	return items, nil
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

	saved, err := module.Change(ctx, c.database, `
INSERT INTO assistant_items (chat, text)
SELECT ?1, value FROM json_each(?2)
WHERE (SELECT count(*) FROM assistant_items WHERE chat = ?1) + json_array_length(?2) <= ?3
ORDER BY key`, chat, string(all), maxItems)
	if err != nil {
		return err
	}

	if !saved {
		return messaging.Refuse("A list has up to %d items. Some have to be removed first.", maxItems)
	}

	return nil
}

func (c checklist) change(ctx context.Context, chat messaging.Address, numbers []int64, kind string) error {
	query := map[string]string{
		markDone:   `UPDATE assistant_items SET done = 1`,
		markOpen:   `UPDATE assistant_items SET done = 0`,
		removeItem: `DELETE FROM assistant_items`,
	}[kind]

	all, err := json.Marshal(numbers)
	if err != nil {
		return fmt.Errorf("write the numbers: %w", err)
	}

	changed, err := module.Change(ctx, c.database,
		query+` WHERE chat = ? AND id IN (SELECT value FROM json_each(?))`, chat, string(all))
	if err != nil {
		return err
	}

	if !changed {
		return messaging.Refuse("The list has no items with those numbers.")
	}

	return nil
}
