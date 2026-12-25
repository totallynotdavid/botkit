package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	joiningName = "joining"

	turnOn = "on"

	// joinEvery is how often to look for a chat to join in.
	joinEvery = time.Minute
)

// The people of a chat know that the bot reads along, because it says so when one
// of them starts it. every is in minutes, quiet_from and quiet_to are hours of the
// clock of the chat, and spoken counts how often the bot joined in on day, a date
// there. looked_at is in Unix seconds.
const joiningSchema = `
CREATE TABLE IF NOT EXISTS assistant_joining (
    chat TEXT PRIMARY KEY,
    community TEXT NOT NULL,
    every INTEGER NOT NULL,
    fewest INTEGER NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    looked_at INTEGER NOT NULL DEFAULT 0,
    day TEXT NOT NULL DEFAULT '',
    spoken INTEGER NOT NULL DEFAULT 0
);
`

// joining lets the bot say something in a chat that nobody asked it for.
type joining struct {
	database *sql.DB
	zones    zones
	recent   *recent
	log      *slog.Logger
	// think answers one turn without the tools that act for a person.
	think func(ctx context.Context, transport messaging.Transport, due restraint, text string, now time.Time) (ai.Exchange, error)
	save  func(ctx context.Context, msg messaging.Message, sent messaging.Sent, parent int64, made ai.Exchange) error
}

// restraint is what holds the bot back in one chat.
type restraint struct {
	unasked.Manners
	unasked.Seen

	chat, community messaging.Address
}

func (j joining) command() module.Command {
	return module.Command{
		Name:        joiningName,
		Description: "Let me join in this chat now and then, without a tag",
		Usage:       joiningName + " [" + turnOn + "|" + off + "]",
		Examples:    []string{joiningName + " " + turnOn, joiningName + " " + off},
		Params:      []messaging.Param{{Name: "state", Description: "Whether I join in", Choices: []string{turnOn, off}}},
		Run:         j.choose,
	}
}

func (j joining) choose(ctx context.Context, req module.Request) error {
	if req.Args == "" {
		return j.show(ctx, req)
	}

	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	switch strings.ToLower(req.Args) {
	case turnOn:
		return j.start(ctx, req)
	case off:
		err := j.end(ctx, req.Message.Chat)
		if err != nil {
			return err
		}

		return req.Reply(ctx, "I no longer read along here, and I only answer when someone tags me.")
	default:
		return req.Incomplete()
	}
}

func (j joining) show(ctx context.Context, req module.Request) error {
	joins, err := j.joins(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if !joins {
		return req.Reply(ctx, "I only answer here when someone tags me. `%s%s %s` lets me join in now and then.", req.Prefix, joiningName, turnOn)
	}

	return req.Reply(ctx, "I read along here and join in now and then. `%s%s %s` ends it.", req.Prefix, joiningName, off)
}

func (j joining) start(ctx context.Context, req module.Request) error {
	zone, err := j.zones.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if zone == nil {
		return messaging.Refuse(zoneUnknown)
	}

	usual := unasked.Usual()

	_, err = module.Change(ctx, j.database, `
INSERT INTO assistant_joining (chat, community, every, fewest, quiet_from, quiet_to, most)
VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING`,
		req.Message.Chat, req.Message.Community, usual.Every, usual.Fewest, usual.QuietFrom, usual.QuietTo, usual.Most)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "From now on I read along here, and now and then I say something without a tag. "+
		"I am quiet at night.\n"+
		"I hold up to %d messages of the last two hours in memory. When there is something to join, Claude reads them. "+
		"If I then say something, I keep them with it for %d days, so that you can answer me. "+
		"`%s%s %s` ends this.", maxRecent, int(keep.Hours())/24, req.Prefix, joiningName, off) //nolint:mnd // the hours of a day.
}

func (j joining) joins(ctx context.Context, chat messaging.Address) (bool, error) {
	var found bool

	err := j.database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM assistant_joining WHERE chat = ?)`, chat).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("read whether the bot joins in: %w", err)
	}

	return found, nil
}

func (j joining) end(ctx context.Context, chat messaging.Address) error {
	j.recent.take(chat)

	_, err := module.Change(ctx, j.database, `DELETE FROM assistant_joining WHERE chat = ?`, chat)

	return err
}

func moveJoining(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE assistant_joining SET community = :target WHERE community = :source AND chat = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move where the bot joins in: %w", err)
	}

	return nil
}

// hear holds msg when the bot joins in its chat. What people ask the bot is left
// out, because it answers that.
func (j joining) hear(ctx context.Context, msg messaging.Overheard) error {
	text := said(msg.Message)
	if !msg.Group || text == "" || msg.ForBot() {
		return nil
	}

	joins, err := j.joins(ctx, msg.Chat)
	if err != nil || !joins {
		return err
	}

	j.recent.add(msg.Chat, line{person: msg.User, name: msg.PushName, text: text, at: msg.Time})

	return nil
}

// run joins in where it is time, one chat after the other.
func (j joining) run(ctx context.Context, transport messaging.Transport, now time.Time) error {
	var chats []restraint

	err := each(ctx, j.database, `
SELECT chat, community, every, fewest, quiet_from, quiet_to, most, note, looked_at, day, spoken
FROM assistant_joining ORDER BY looked_at, chat`, func(rows *sql.Rows) error {
		one, err := scanRestraint(rows)
		chats = append(chats, one)

		return err
	})
	if err != nil {
		return err
	}

	var failures []error

	for index := range chats {
		err := j.consider(ctx, transport, chats[index], now)
		if err != nil {
			failures = append(failures, fmt.Errorf("join in %s: %w", chats[index].chat, err))
		}
	}

	return errors.Join(failures...)
}

func scanRestraint(rows *sql.Rows) (restraint, error) {
	var (
		one    restraint
		looked int64
	)

	err := rows.Scan(&one.chat, &one.community, &one.Every, &one.Fewest, &one.QuietFrom, &one.QuietTo, &one.Most, &one.Note,
		&looked, &one.Day, &one.Spoken)
	one.LookedAt = time.Unix(looked, 0)

	if err != nil {
		return one, fmt.Errorf("read where the bot joins in: %w", err)
	}

	return one, nil
}

// consider joins the conversation of a chat, when there is one and the bot may.
// It looks at each message once, also when it then says nothing or fails.
func (j joining) consider(ctx context.Context, transport messaging.Transport, due restraint, now time.Time) error {
	zone, err := j.zones.of(ctx, due.chat)
	if err != nil {
		return err
	}

	if zone == nil {
		zone = time.UTC
	}

	due.New, due.Newest = j.recent.state(due.chat, now)
	if due.Held(&due.Seen, now.In(zone)) != "" {
		return nil
	}

	_, err = module.Change(ctx, j.database, `UPDATE assistant_joining SET looked_at = ? WHERE chat = ?`, now.Unix(), due.chat)
	if err != nil {
		return err
	}

	return j.look(ctx, transport, due, now.In(zone))
}

// look says what the model wants to say, if it wants to and there is money for it.
func (j joining) look(ctx context.Context, transport messaging.Transport, due restraint, now time.Time) error {
	made, parts, err := j.ask(ctx, transport, due, now)

	refusal, refused := errors.AsType[*messaging.RefusalError](err)

	switch {
	case refused:
		j.log.InfoContext(ctx, "no money to join in", "chat", due.chat, "reason", refusal.Text)

		return nil
	case errors.Is(err, ai.ErrNoAnswer):
		return nil
	case err != nil:
		return err
	case len(parts) == 0 && !made.Used.Acted():
		return nil
	default:
		return j.speak(ctx, transport, due, made, parts, now)
	}
}

// ask shows the model what people said, and returns the messages it wants to send.
func (j joining) ask(
	ctx context.Context, transport messaging.Transport, due restraint, now time.Time,
) (ai.Exchange, []string, error) {
	heard := j.recent.take(due.chat)
	said := heard.tell(now.Location())

	made, err := j.think(ctx, transport, due, unasked.Invite(said, due.Note), now)
	if err != nil {
		return ai.Exchange{}, nil, err
	}

	made.Question.Text = unasked.Kept(said)

	return made, unasked.Parts(heard.names().replace(made.Answer)), nil
}

// speak sends the parts and keeps them, so that people can reply to each.
func (j joining) speak(
	ctx context.Context, transport messaging.Transport, due restraint, made ai.Exchange, parts []string, now time.Time,
) error {
	_, err := module.Change(ctx, j.database,
		`UPDATE assistant_joining SET spoken = CASE day WHEN ?1 THEN spoken + 1 ELSE 1 END, day = ?1 WHERE chat = ?2`,
		unasked.DayOf(now), due.chat)
	if err != nil {
		return err
	}

	all := messaging.Sent{Chat: due.chat}

	for _, part := range parts {
		sent, err := transport.SendText(ctx, due.chat, part)
		if err != nil {
			return fmt.Errorf("say it: %w", err)
		}

		all.IDs = append(all.IDs, sent.IDs...)
	}

	made.Answer = strings.Join(parts, "\n\n")

	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	return j.save(saving, messaging.Message{Chat: due.chat}, all, 0, made)
}

func (j joining) page() []module.Section {
	return []module.Section{{
		Title: "Joining in",
		About: "The chats where the bot says something without a tag. A chat starts this with the joining command, so that its members know that the bot reads along.",
		Read:  j.read,
		RowActions: []module.Action{{
			Label: "Change",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, asked unasked.Manners) (string, error) {
				return saved, j.change(ctx, messaging.Address(chat), asked)
			}),
		}, {
			Label: "Stop", Confirm: "Stop joining in there?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				return "Stopped.", j.end(ctx, messaging.Address(chat))
			}),
		}},
	}}
}

func (j joining) change(ctx context.Context, chat messaging.Address, asked unasked.Manners) error {
	err := asked.Check()
	if err != nil {
		return err
	}

	_, err = module.Change(ctx, j.database, `
UPDATE assistant_joining SET every = ?, fewest = ?, quiet_from = ?, quiet_to = ?, most = ?, note = ? WHERE chat = ?`,
		asked.Every, asked.Fewest, asked.QuietFrom, asked.QuietTo, asked.Most, asked.Note, chat)

	return err
}

func (j joining) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	content := module.Content{
		Columns: []string{chatColumn, "Looks", "After", "Quiet", "Most", "About the chat"}, Empty: "The bot only speaks when someone tags it.",
	}

	err := each(ctx, j.database, `
SELECT chat, community, every, fewest, quiet_from, quiet_to, most, note, looked_at, day, spoken
FROM assistant_joining ORDER BY chat`, func(rows *sql.Rows) error {
		one, err := scanRestraint(rows)

		content.Rows = append(content.Rows, module.Row{
			ID: string(one.chat),
			Cells: []any{
				visit.Chat(ctx, one.chat), fmt.Sprintf("Every %d minutes", one.Every), fmt.Sprintf("%d messages", one.Fewest),
				one.QuietHours(), fmt.Sprintf("%d a day", one.Most), one.Note,
			},
			Values: one.Values(),
		})

		return err
	})

	return content, err
}
