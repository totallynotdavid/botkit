package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	chatColumn = "Chat"
	saved      = "Saved."

	// spendingDays is how many bars the chart of the spending has.
	spendingDays = 30
	// spendingDecimals show an answer that costs less than a cent.
	spendingDecimals = 4
)

// The website shows what every chat keeps, so a row there needs its chat as well
// as its number.
func rowOf(chat messaging.Address, number int64) string {
	return strconv.FormatInt(number, 10) + " " + string(chat)
}

func (m memories) page() []module.Section {
	type fact struct {
		Chat messaging.Address `label:"Chat"`
		Text string            `about:"One short sentence that makes sense on its own" label:"What to remember"`
	}

	return []module.Section{{
		Title: "Memories",
		About: "What people asked the bot to remember. It reads those of a chat with each question there.",
		Read:  m.read,
		Actions: []module.Action{{
			Label: "Add",
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, asked fact) (string, error) {
				return saved, m.save(ctx, asked.Chat, visit.Now, asked.Text)
			}),
		}},
		RowActions: []module.Action{{
			Label: "Forget", Confirm: "Forget this for good?",
			Run: onNumber("Forgotten.", m.drop),
		}},
	}}
}

func (m memories) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	kept, err := m.query(ctx, selectMemories+`ORDER BY id DESC`)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Memory", chatColumn, "Since"}, Empty: "Nothing yet. People tag the bot and ask it to remember something.",
	}
	for _, one := range kept {
		content.Rows = append(content.Rows, module.Row{
			ID: rowOf(one.chat, one.id), Cells: []any{one.text, visit.Chat(ctx, one.chat), one.at},
		})
	}

	return content, nil
}

func (r reminders) page() []module.Section {
	return []module.Section{{
		Title: "Reminders",
		About: "What the bot will say, the next one first.",
		Read:  r.read,
		RowActions: []module.Action{{
			Label: "Delete", Confirm: "Delete this reminder?",
			Run: onNumber("Deleted.", r.cancel),
		}},
	}}
}

func (r reminders) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	planned, err := r.query(ctx, selectReminders+`ORDER BY next_at, id`)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Reminder", "For", chatColumn, "Next", "Repeats"},
		Empty:   "No reminders. People tag the bot and ask for one.",
	}

	for index := range planned {
		one := &planned[index]
		content.Rows = append(content.Rows, module.Row{
			ID:    rowOf(one.chat, one.id),
			Cells: []any{one.text, one.name, visit.Chat(ctx, one.chat), one.next, one.often()},
		})
	}

	return content, nil
}

func (c checklist) page() []module.Section {
	type added struct {
		Chat messaging.Address `label:"Chat"`
		Text string            `label:"Item"`
	}

	changed := func(kind string) func(context.Context, messaging.Address, int64) error {
		return func(ctx context.Context, chat messaging.Address, number int64) error {
			return c.change(ctx, chat, []int64{number}, kind)
		}
	}

	return []module.Section{{
		Title: "Lists",
		About: "Each chat has one list, such as for shopping.",
		Read:  c.read,
		Actions: []module.Action{{
			Label: "Add",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, asked added) (string, error) {
				return "Added.", c.add(ctx, asked.Chat, []string{asked.Text})
			}),
		}},
		RowActions: []module.Action{
			{Label: "Done", Run: onNumber("Marked as done.", changed(markDone))},
			{Label: "Not done", Run: onNumber("Marked as not done.", changed(markOpen))},
			{Label: "Remove", Confirm: "Remove this item?", Run: onNumber("Removed.", changed(removeItem))},
		},
	}}
}

func (c checklist) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	items, err := c.query(ctx, selectItems+`ORDER BY chat, id`)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Item", chatColumn, "State"}, Empty: "Every list is empty. People tag the bot and tell it what to add.",
	}

	for _, one := range items {
		state := "Open"
		if one.done {
			state = "Done"
		}

		content.Rows = append(content.Rows, module.Row{
			ID: rowOf(one.chat, one.id), Cells: []any{one.text, visit.Chat(ctx, one.chat), state},
		})
	}

	return content, nil
}

func (t tones) page() []module.Section {
	type manner struct {
		Chat messaging.Address `label:"Chat"`
		Tone string            `about:"In a few words, such as: informal, with dry humour" label:"How to sound"`
	}

	type change struct {
		Tone string `about:"In a few words. Leave it empty for the usual tone" label:"How to sound" optional:"true"`
	}

	return []module.Section{{
		Title: "Tones",
		About: "How the bot sounds in the chats that chose it.",
		Read:  t.read,
		Actions: []module.Action{{
			Label: "Choose for a chat",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, asked manner) (string, error) {
				_, err := t.set(ctx, asked.Chat, asked.Tone)

				return saved, err
			}),
		}},
		RowActions: []module.Action{{
			Label: "Change",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, asked change) (string, error) {
				_, err := t.set(ctx, messaging.Address(chat), asked.Tone)

				return saved, err
			}),
		}},
	}}
}

func (t tones) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	content := module.Content{Columns: []string{chatColumn, "Tone"}, Empty: "The bot sounds as usual everywhere."}

	err := each(ctx, t.database, `SELECT chat, tone FROM assistant_tones ORDER BY chat`, func(rows *sql.Rows) error {
		var (
			chat messaging.Address
			tone string
		)

		err := rows.Scan(&chat, &tone)
		content.Rows = append(content.Rows, module.Row{
			ID: string(chat), Cells: []any{visit.Chat(ctx, chat), tone}, Values: map[string]any{"tone": tone},
		})

		return err
	})

	return content, err
}

func (d digests) page() []module.Section {
	return []module.Section{{
		Title: "Digests",
		About: "The chats that get a summary. A chat starts its own with the digest command, so that its members know that the bot keeps their messages.",
		Read:  d.read,
		RowActions: []module.Action{{
			Label: "Stop", Confirm: "Stop this digest and delete the messages kept for it?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				return "Stopped.", d.end(ctx, messaging.Address(chat))
			}),
		}},
	}}
}

func (d digests) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	content := module.Content{Columns: []string{chatColumn, "How often", "Next"}, Empty: "No chat asked for a digest."}

	err := each(ctx, d.database, `SELECT chat, days, next_at FROM assistant_digests ORDER BY next_at, chat`, func(rows *sql.Rows) error {
		var (
			one  digest
			next int64
		)

		err := rows.Scan(&one.chat, &one.days, &next)
		content.Rows = append(content.Rows, module.Row{
			ID: string(one.chat), Cells: []any{visit.Chat(ctx, one.chat), one.String(), time.Unix(next, 0)},
		})

		return err
	})

	return content, err
}

func (s spending) page() []module.Section {
	return []module.Section{{
		Title: "Spending",
		About: "What the answers cost.",
		Read:  s.total,
	}, {
		Title: "Communities",
		About: fmt.Sprintf("Each may spend $%s in 30 days. All direct chats share one limit.", s.community),
		Read: s.payers(`SELECT community, community AS payer, '', sum(micros), count(*) FROM assistant_spending
WHERE at > ? GROUP BY community ORDER BY sum(micros) DESC`, "Community", communityWindow, s.community),
	}, {
		Title: "People",
		About: fmt.Sprintf("Each may spend $%s in 24 hours.", s.person),
		Read: s.payers(`SELECT person, max(community), max(chat), sum(micros), count(*) FROM assistant_spending
WHERE at > ? GROUP BY person ORDER BY sum(micros) DESC`, "Person", personWindow, s.person),
	}}
}

// total adds up the answers of the window that limits a community. The bars are
// days of the host, so they leave out the end of the day before the first one.
func (s spending) total(ctx context.Context, visit module.Visit) (module.Content, error) {
	var (
		perDay    [spendingDays]ai.Dollars
		sum, last ai.Dollars
		answers   int
	)

	today := visit.Now.Local() //nolint:gosmopolitan // the operator chose the clock of the host.
	midnight := func(ago int) time.Time {
		return time.Date(today.Year(), today.Month(), today.Day()-ago, 0, 0, 0, 0, today.Location())
	}

	err := each(ctx, s.database, `SELECT micros, at FROM assistant_spending WHERE at > ?`, func(rows *sql.Rows) error {
		var (
			cost ai.Dollars
			unix int64
		)

		err := rows.Scan(&cost, &unix)
		answered := time.Unix(unix, 0)

		ago := 0
		for ago < spendingDays && answered.Before(midnight(ago)) {
			ago++
		}

		if ago < spendingDays {
			perDay[ago] += cost
		}

		sum += cost
		answers++

		if answered.After(visit.Now.Add(-personWindow)) {
			last += cost
		}

		return err
	}, visit.Now.Add(-communityWindow).Unix())

	content := module.Content{Figures: []module.Figure{
		{Label: "Last 24 hours", Value: "$" + last.String()},
		{Label: "Last 30 days", Value: "$" + sum.String()},
		{Label: "Answers in 30 days", Value: strconv.Itoa(answers)},
	}}

	content.Days = module.Days{Unit: "$", Decimals: spendingDecimals}
	for ago := spendingDays - 1; ago >= 0; ago-- {
		content.Days.Bars = append(content.Days.Bars, module.Day{
			Day: midnight(ago), Amount: perDay[ago].Float(),
		})
	}

	return content, err
}

// payers reads who spent how much of limit within window.
func (s spending) payers(query, column string, window time.Duration, limit ai.Dollars) func(context.Context, module.Visit) (module.Content, error) {
	return func(ctx context.Context, visit module.Visit) (module.Content, error) {
		content := module.Content{
			Columns: []string{column, "Spent", "Of the limit", "Answers"}, Empty: "Nobody asked the bot anything.",
		}

		err := each(ctx, s.database, query, func(rows *sql.Rows) error {
			var (
				payer, community, chat messaging.Address
				cost                   ai.Dollars
				answers                int64
			)

			err := rows.Scan(&payer, &community, &chat, &cost, &answers)
			content.Rows = append(content.Rows, module.Row{ID: string(payer), Cells: []any{
				nameOf(ctx, visit, payer, community, chat), "$" + cost.String(), strconv.Itoa(int(100*cost/limit)) + "%", answers,
			}})

			return err
		}, visit.Now.Add(-window).Unix())

		return content, err
	}
}

// nameOf is who paid. A digest is paid by its chat, in the place of a person, and
// so is what the bot says without a tag.
func nameOf(ctx context.Context, visit module.Visit, payer, community, chat messaging.Address) string {
	switch {
	case payer == directChats:
		return "Direct chats"
	case payer == community:
		return visit.Chat(ctx, payer)
	case payer == chat && community != directChats:
		return "Unasked in " + visit.Chat(ctx, payer)
	default:
		return visit.Person(ctx, payer)
	}
}

// onNumber makes a button for a row that rowOf named. It says said.
func onNumber(said string, run func(ctx context.Context, chat messaging.Address, number int64) error) module.ActionRun {
	return module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
		written, chat, _ := strings.Cut(row, " ")

		number, err := strconv.ParseInt(written, 10, 64)
		if err != nil {
			return "", messaging.Refuse("There is no such row.")
		}

		return said, run(ctx, messaging.Address(chat), number)
	})
}

// each runs read on every row of query.
func each(ctx context.Context, database *sql.DB, query string, read func(rows *sql.Rows) error, args ...any) error {
	rows, err := database.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("read what the page shows: %w", err)
	}

	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var failure error
	for failure == nil && rows.Next() {
		failure = read(rows)
	}

	err = errors.Join(failure, rows.Err())
	if err != nil {
		return fmt.Errorf("read what the page shows: %w", err)
	}

	return nil
}
