package azumi

import (
	"context"
	"database/sql"
	"encoding/json"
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

// Times are Unix seconds. done_at is 0 while the item is open.
const checklistSchema = `
CREATE TABLE IF NOT EXISTS azumi_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    done_by TEXT NOT NULL DEFAULT '',
    done_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS azumi_items_chat ON azumi_items (chat, done_at);
`

const checklistGuide = `The checklist of this chat:
- Everyone in the chat shares it. You always see it, so read it out without a tool.
- Match what people say to an item by its meaning. When two items fit, ask which one.
- An item that someone finished is completed, not removed. Remove one that was a mistake or is not wanted any more.`

type item struct {
	id     int64
	text   string
	doneBy string
}

// checklist is the one list that each chat has.
type checklist struct {
	database *sql.DB
}

func (c checklist) module() module.Module {
	return module.Module{
		Name: checklistFeature, About: "Keeps a checklist for each chat.",
		Guide: checklistGuide, Knows: c.known, Tools: c.tools(), OnDelete: deleteItems,
		Glance:  counts(c.database, "Open checklist items", `azumi_items WHERE done_at = 0`),
		Carries: []module.Cargo{{Title: "Checklist items", List: c.loads, Carry: carryItem}},
	}
}

func (c checklist) loads(ctx context.Context, chat messaging.Address) ([]module.Load, error) {
	items, err := c.query(ctx, `WHERE chat = ? ORDER BY done_at > 0, id`, chat)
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

func carryItem(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	query := `UPDATE azumi_items SET chat = ? WHERE chat = ? AND id = ?`
	if trip.IsCopy {
		query = `INSERT INTO azumi_items (chat, text, done_by, done_at)
SELECT ?, text, done_by, done_at FROM azumi_items WHERE chat = ? AND id = ?`
	}

	return module.CarryRow(ctx, change, query, trip.To, trip.From, trip.Load)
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
	open, err := c.query(ctx, `WHERE chat = ? AND done_at = 0 ORDER BY id`, chat)
	if err != nil {
		return "", err
	}

	done, err := c.query(ctx, `WHERE chat = ? AND done_at > 0 ORDER BY done_at DESC, id DESC LIMIT ?`, chat, shownDone)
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

	added, err := c.change(ctx, `INSERT INTO azumi_items (chat, text) SELECT ?, value FROM json_each(?) ORDER BY key`,
		chat, list(wanted))

	return "Added: " + named(added), err
}

func (c checklist) complete(ctx context.Context, msg messaging.Message, numbers []int64) (string, error) {
	done, err := c.change(ctx, `
UPDATE azumi_items SET done_by = ?, done_at = ?
WHERE chat = ? AND done_at = 0 AND id IN (SELECT value FROM json_each(?))`,
		module.Preview(msg.PushName), msg.Time.Unix(), msg.Chat, list(numbers))
	if err == nil && len(done) == 0 {
		return "", messaging.Refuse("None of these is an open item of this chat.")
	}

	return "Done: " + named(done), err
}

func (c checklist) reopen(ctx context.Context, chat messaging.Address, numbers []int64) (string, error) {
	opened, err := c.change(ctx, `
UPDATE azumi_items SET done_by = '', done_at = 0
WHERE chat = ? AND done_at > 0 AND id IN (SELECT value FROM json_each(?))`, chat, list(numbers))
	if err == nil && len(opened) == 0 {
		return "", messaging.Refuse("None of these is a completed item of this chat.")
	}

	return "Open again: " + named(opened), err
}

func (c checklist) remove(ctx context.Context, chat messaging.Address, numbers []int64, isDone bool) (string, error) {
	removed, err := c.change(ctx, `
DELETE FROM azumi_items
WHERE chat = ? AND (id IN (SELECT value FROM json_each(?)) OR (? AND done_at > 0))`, chat, list(numbers), isDone)
	if err == nil && len(removed) == 0 {
		return "", messaging.Refuse("Nothing on the checklist of this chat matches.")
	}

	return "Removed: " + named(removed), err
}

// change writes, and returns the items that it changed.
func (c checklist) change(ctx context.Context, statement string, args ...any) ([]item, error) {
	return module.Read(ctx, c.database, scanItem, statement+` RETURNING id, text, done_by`, args...)
}

func (c checklist) query(ctx context.Context, which string, args ...any) ([]item, error) {
	return module.Read(ctx, c.database, scanItem, `SELECT id, text, done_by FROM azumi_items `+which, args...)
}

func scanItem(rows *sql.Rows) (item, error) {
	var one item

	err := rows.Scan(&one.id, &one.text, &one.doneBy)

	return one, err
}

// list is values as a query takes them, for json_each.
func list[T string | int64](values []T) string {
	if values == nil {
		return "[]" // A null would be one row, which NOT IN matches with nothing.
	}

	encoded, err := json.Marshal(values)
	if err != nil {
		panic(fmt.Sprintf("azumi: encode a list: %v", err)) // Neither type can fail.
	}

	return string(encoded)
}

func named(items []item) string {
	names := make([]string, 0, len(items))
	for _, one := range items {
		names = append(names, fmt.Sprintf("[%d] %s", one.id, one.text))
	}

	return strings.Join(names, "; ")
}

func deleteItems(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_items WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the checklist of a chat: %w", err)
	}

	return nil
}
