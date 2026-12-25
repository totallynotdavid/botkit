package yunta

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	memoryFeature = "memory"
	titleMemories = "Memories"

	// everywhere is the chat of a memory that every chat has.
	everywhere messaging.Address = ""

	thisChat  = "this chat"
	everyChat = "everywhere"
)

// Times are Unix seconds. The chat is empty for what holds in every chat.
const memorySchema = `
CREATE TABLE IF NOT EXISTS yunta_memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    author TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS yunta_memories_chat ON yunta_memories (chat);
`

const memoryGuide = `What you remember:
- When someone asks you to remember something, save it and confirm in one short line.
- Also save, without being asked, what is clearly meant to last: a decision, a deadline, a preference. Do not save chatter.
- Use what you remember when it helps, without saying that you remembered it.
- When a memory is wrong or out of date, forget it, and save the new one if there is one.
- Save for everywhere only a lasting instruction about how you behave, or a fact about yourself. Whatever is about people or their plans stays in this chat.`

type memory struct {
	id     int64
	chat   messaging.Address
	text   string
	author string
	at     time.Time
}

type memories struct {
	database *sql.DB
	zone     *time.Location
}

func (m memories) module() module.Module {
	return module.Module{
		Name: memoryFeature, About: "Remembers what people tell it to, in one chat or in all.",
		Guide: memoryGuide, Knows: m.known, Tools: m.tools(), Page: m.page(), OnDelete: deleteMemories,
		Glance:  counts(m.database, titleMemories, `yunta_memories`),
		Carries: []module.Cargo{{Title: titleMemories, List: m.loads, Carry: carryMemory}},
	}
}

func (m memories) loads(ctx context.Context, chat messaging.Address) ([]module.Load, error) {
	kept, err := m.query(ctx, `WHERE chat = ? ORDER BY id`, chat)
	loads := make([]module.Load, 0, len(kept))

	for _, one := range kept {
		loads = append(loads, module.Load{ID: strconv.FormatInt(one.id, 10), Label: one.text, Detail: one.author, At: one.at})
	}

	return loads, err
}

func carryMemory(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	query := `UPDATE yunta_memories SET chat = ? WHERE chat = ? AND id = ?`
	if trip.IsCopy {
		query = `INSERT INTO yunta_memories (chat, text, author, at)
SELECT ?, text, author, at FROM yunta_memories WHERE chat = ? AND id = ?`
	}

	return module.CarryRow(ctx, change, query, trip.To, trip.From, trip.Load)
}

func (m memories) tools() []module.Tool {
	type fact struct {
		Text  string `about:"One short sentence that makes sense on its own, with dates written out"`
		Scope string `about:"Where it holds. Without it, in this chat"                               choices:"this chat,everywhere" optional:"true"`
	}

	type chosen struct {
		Number int64 `about:"The number of the memory"`
	}

	return []module.Tool{{
		Name:        "remember",
		Description: "Remember something for good.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked fact) (string, error) {
			chat, where := req.Message.Chat, thisChat
			if asked.Scope == everyChat {
				chat, where = everywhere, everyChat
			}

			number, err := m.save(ctx, memory{
				chat: chat, text: strings.TrimSpace(asked.Text), author: module.Preview(req.Message.PushName), at: req.Message.Time,
			})

			return fmt.Sprintf("Saved as [%d], for %s.", number, where), err
		}),
	}, {
		Name:        "forget",
		Description: "Forget one of the things you remember, for good.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked chosen) (string, error) {
			return m.forget(ctx, req.Message.Chat, asked.Number)
		}),
	}}
}

// known is what the model reads of the memories of chat with each question.
func (m memories) known(ctx context.Context, chat messaging.Address) (string, error) {
	kept, err := m.query(ctx, `WHERE chat IN (?, ?) ORDER BY id`, chat, everywhere)
	if err != nil {
		return "", err
	}

	if len(kept) == 0 {
		return "You remember nothing about this chat yet.", nil
	}

	lines := []string{"What you remember, each with its number:"}

	for _, one := range kept {
		scope := ""
		if one.chat == everywhere {
			scope = "(" + everyChat + ") "
		}

		lines = append(lines, fmt.Sprintf("[%d] %s%s (from %s, %s)",
			one.id, scope, one.text, one.author, one.at.In(m.zone).Format(time.DateOnly)))
	}

	return strings.Join(lines, "\n"), nil
}

func (m memories) save(ctx context.Context, fact memory) (int64, error) {
	if fact.text == "" {
		return 0, messaging.Refuse("There is nothing to remember.")
	}

	err := module.CheckLength(fact.text)
	if err != nil {
		return 0, err
	}

	saved, err := m.database.ExecContext(ctx, `INSERT INTO yunta_memories (chat, text, author, at) VALUES (?, ?, ?, ?)`,
		fact.chat, fact.text, fact.author, fact.at.Unix())
	if err != nil {
		return 0, fmt.Errorf("save a memory: %w", err)
	}

	number, err := saved.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("number a memory: %w", err)
	}

	return number, nil
}

// forget drops a memory that chat can see, so that nobody deletes what another
// chat keeps.
func (m memories) forget(ctx context.Context, chat messaging.Address, number int64) (string, error) {
	dropped, err := module.Read(ctx, m.database, scanText,
		`DELETE FROM yunta_memories WHERE id = ? AND chat IN (?, ?) RETURNING text`, number, chat, everywhere)
	if err != nil {
		return "", err
	}

	if len(dropped) == 0 {
		return "", messaging.Refuse("You remember nothing with the number %d here.", number)
	}

	return "Forgot: " + dropped[0], nil
}

func (m memories) query(ctx context.Context, which string, args ...any) ([]memory, error) {
	return module.Read(ctx, m.database, func(rows *sql.Rows) (memory, error) {
		var (
			one     memory
			seconds int64
		)

		err := rows.Scan(&one.id, &one.chat, &one.text, &one.author, &seconds)
		one.at = time.Unix(seconds, 0)

		return one, err
	}, `SELECT id, chat, text, author, at FROM yunta_memories `+which, args...)
}

func deleteMemories(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM yunta_memories WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the memories of a chat: %w", err)
	}

	return nil
}

func (m memories) page() []module.Section {
	type place struct {
		Chat messaging.Address `label:"Chat"`
	}

	return []module.Section{{
		Title: titleMemories,
		About: "What the bot remembers. It reads those of a chat, and those of everywhere, with each question.",
		Read:  m.read,
		Actions: []module.Action{{
			Label: "Clear a chat",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, asked place) (string, error) {
				return "Cleared.", m.drop(ctx, `WHERE chat = ?`, asked.Chat)
			}),
		}, {
			Label: "Clear all", Confirm: "Forget everything, in every chat?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, _ struct{}) (string, error) {
				return "Cleared.", m.drop(ctx, ``)
			}),
		}},
		RowActions: []module.Action{{
			Label: "Forget", Confirm: "Forget this for good?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, number string, _ struct{}) (string, error) {
				return "Forgotten.", m.drop(ctx, `WHERE id = ?`, number)
			}),
		}},
	}}
}

func (m memories) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	kept, err := m.query(ctx, `ORDER BY id DESC`)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{Columns: []string{"Memory", columnChat, "From", "Since"}, Empty: "Nothing remembered yet."}

	for _, one := range kept {
		where := "Everywhere"
		if one.chat != everywhere {
			where = visit.Chat(ctx, one.chat)
		}

		content.Rows = append(content.Rows, module.Row{
			ID: strconv.FormatInt(one.id, 10), Cells: []any{one.text, where, one.author, one.at},
		})
	}

	return content, nil
}

func (m memories) drop(ctx context.Context, which string, args ...any) error {
	_, err := module.Change(ctx, m.database, `DELETE FROM yunta_memories `+which, args...)

	return err
}

// scanText reads a row of one text.
func scanText(rows *sql.Rows) (string, error) {
	var text string

	err := rows.Scan(&text)

	return text, err
}
