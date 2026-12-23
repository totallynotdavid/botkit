package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// The model reads all reminders of a chat with each question.
	maxReminders = 25
	maxReminder  = 300

	// maxLate is how late a reminder still goes out, when the bot was down or the
	// service refused it.
	maxLate = 12 * time.Hour
	// noticed is how late a reminder has to be to say when it was due.
	noticed = 5 * time.Minute

	maxMinutes = 366 * 24 * 60

	dueLayout = "2006-01-02 15:04"

	everyDay  = "day"
	everyWeek = "week"
)

var errTooLate = errors.New("it is too late to send it")

// first_at is the first time of a reminder, which the later ones are counted
// from, and days is what lies between two of them, or 0 for one that does not
// repeat. Times are Unix seconds.
const remindersSchema = `
CREATE TABLE IF NOT EXISTS assistant_reminders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    community TEXT NOT NULL,
    person TEXT NOT NULL,
    name TEXT NOT NULL,
    text TEXT NOT NULL,
    days INTEGER NOT NULL,
    zone TEXT NOT NULL,
    first_at INTEGER NOT NULL,
    next_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_reminders_chat ON assistant_reminders (chat);
CREATE INDEX IF NOT EXISTS assistant_reminders_next ON assistant_reminders (next_at);
`

type reminder struct {
	id int64
	// community is where person is a member, and "" in a direct chat.
	chat, community, person messaging.Address
	name, text              string
	days                    int
	zone                    *time.Location
	first, next             time.Time
}

// daysOf is the days between two times of a reminder that repeats every so often.
func daysOf(every string) (int, bool) {
	const week = 7

	switch every {
	case "":
		return 0, true
	case everyDay:
		return 1, true
	case everyWeek:
		return week, true
	default:
		return 0, false
	}
}

// after is the first time of a repeated reminder that comes after now. It counts
// on the calendar, so the reminder keeps its hour when the clocks change.
func (r *reminder) after(now time.Time) time.Time {
	first := r.first.In(r.zone)

	next := first
	for days := r.days; !next.After(now); days += r.days {
		next = time.Date(first.Year(), first.Month(), first.Day()+days, first.Hour(), first.Minute(), first.Second(), 0, r.zone)
	}

	return next
}

// when is the next time and how often, for the model and for the list.
func (r *reminder) when() string {
	next := r.next.In(r.zone).Format(momentLayout) + " " + r.zone.String()

	switch r.days {
	case 0:
		return next
	case 1:
		return next + ", every " + everyDay
	default:
		return next + ", every " + everyWeek
	}
}

type reminders struct {
	database *sql.DB
	zones    zones
}

type wanted struct {
	Text    string `about:"What to say, in their language. Their name goes before it. Copy a mention of someone else as written."`
	At      string `about:"The date and time in the timezone of the chat, such as 2026-05-31 18:30"                               optional:"true"`
	Minutes int    `about:"Minutes from now, such as 120 for \"in two hours\""                                                    optional:"true"`
	Every   string `choices:"day,week"                                                                                            optional:"true"`
}

func (r reminders) tools() []module.Tool {
	type number struct {
		ID int64 `about:"The number of the reminder"`
	}

	return []module.Tool{{
		Name: "remind",
		Description: "Send a message to this chat later. It mentions the person who writes to you. " +
			"Use it only when that person asks for a reminder. Give either at or minutes, and every only for one that repeats. " +
			"Then tell them the day and time that the tool returns.",
		Place: module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked wanted) (string, error) {
			return r.add(ctx, req.Message, asked)
		}),
	}, {
		Name:        "cancel_reminder",
		Description: "Delete a reminder of this chat, when someone asks for that.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked number) (string, error) {
			return "Deleted.", r.cancel(ctx, req.Message.Chat, asked.ID)
		}),
	}}
}

func (r reminders) add(ctx context.Context, msg messaging.Message, asked wanted) (string, error) {
	planned := reminder{
		chat: msg.Chat, person: msg.User, name: msg.PushName, text: strings.Join(strings.Fields(asked.Text), " "),
	}
	if msg.Group {
		planned.community = msg.Community
	}

	if planned.text == "" {
		return "", messaging.Refuse("Say what to remind them of.")
	}

	if utf8.RuneCountInString(planned.text) > maxReminder {
		return "", messaging.Refuse("That is too long. A reminder has up to %d characters.", maxReminder)
	}

	days, known := daysOf(asked.Every)
	if !known {
		return "", messaging.Refuse("A reminder repeats every day or every week, or not at all.")
	}

	planned.days = days

	err := r.date(ctx, &planned, msg.Time, asked)
	if err != nil {
		return "", err
	}

	saved, err := module.Change(ctx, r.database, `
INSERT INTO assistant_reminders (chat, community, person, name, text, days, zone, first_at, next_at)
SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8 WHERE (SELECT count(*) FROM assistant_reminders WHERE chat = ?1) < ?9`,
		planned.chat, planned.community, planned.person, planned.name, planned.text, planned.days, planned.zone.String(),
		planned.first.Unix(), maxReminders)
	if err != nil {
		return "", err
	}

	if !saved {
		return "", messaging.Refuse("This chat has %d reminders, which is the most. One has to be deleted first.", maxReminders)
	}

	return "Set for " + planned.when() + ".", nil
}

// date sets when planned is due. One that is counted from now and does not
// repeat needs no timezone.
func (r reminders) date(ctx context.Context, planned *reminder, now time.Time, asked wanted) error {
	zone, err := r.zones.of(ctx, planned.chat)
	if err != nil {
		return err
	}

	if (asked.At == "") == (asked.Minutes == 0) {
		return messaging.Refuse("Give either at or minutes.")
	}

	if zone == nil {
		if asked.At != "" || planned.days != 0 {
			return messaging.Refuse("The timezone of this chat is not known. Ask which city they are in. " +
				"When they say it, call set_timezone and then this tool again.")
		}

		zone = time.UTC
	}

	planned.zone = zone

	planned.first, err = asked.time(now, zone)
	if err != nil {
		return err
	}

	planned.next = planned.first

	if !planned.first.After(now) {
		return messaging.Refuse("%s has passed. It is %s now.", planned.when(), now.In(zone).Format(momentLayout))
	}

	return nil
}

func (w wanted) time(now time.Time, zone *time.Location) (time.Time, error) {
	if w.At == "" {
		if w.Minutes < 1 || w.Minutes > maxMinutes {
			return time.Time{}, messaging.Refuse("minutes goes from 1 to %d.", maxMinutes)
		}

		return now.Add(time.Duration(w.Minutes) * time.Minute), nil
	}

	at, err := time.ParseInLocation(dueLayout, strings.Replace(w.At, "T", " ", 1), zone)
	if err != nil {
		return time.Time{}, messaging.Refuse("Write the time as in 2026-05-31 18:30.")
	}

	return at, nil
}

func (r reminders) cancel(ctx context.Context, chat messaging.Address, number int64) error {
	dropped, err := module.Change(ctx, r.database, `DELETE FROM assistant_reminders WHERE chat = ? AND id = ?`, chat, number)
	if err != nil {
		return err
	}

	if !dropped {
		return messaging.Refuse("There is no reminder %d.", number)
	}

	return nil
}

const selectReminders = `
SELECT id, chat, community, person, name, text, days, zone, first_at, next_at FROM assistant_reminders `

// of returns the reminders of chat, the next one first.
func (r reminders) of(ctx context.Context, chat messaging.Address) ([]reminder, error) {
	return r.query(ctx, selectReminders+`WHERE chat = ? ORDER BY next_at, id`, chat)
}

func (r reminders) query(ctx context.Context, query string, arg any) ([]reminder, error) {
	rows, err := r.database.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("read the reminders: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var found []reminder

	for rows.Next() {
		var (
			one         reminder
			zone        string
			first, next int64
		)

		err := rows.Scan(&one.id, &one.chat, &one.community, &one.person, &one.name, &one.text, &one.days, &zone,
			&first, &next)
		if err != nil {
			return nil, fmt.Errorf("read a reminder: %w", err)
		}

		one.first, one.next = time.Unix(first, 0), time.Unix(next, 0)

		one.zone, err = time.LoadLocation(zone)
		if err != nil {
			return nil, fmt.Errorf("load the timezone of reminder %d: %w", one.id, err)
		}

		found = append(found, one)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the reminders: %w", err)
	}

	return found, nil
}

// sendDue sends the reminders whose time has come.
func (r reminders) sendDue(ctx context.Context, transport messaging.Transport, now time.Time) error {
	due, err := r.query(ctx, selectReminders+`WHERE next_at <= ? ORDER BY next_at, id`, now.Unix())
	if err != nil {
		return err
	}

	failures := make([]error, 0, len(due))
	for index := range due {
		failures = append(failures, r.send(ctx, transport, &due[index], now))
	}

	return errors.Join(failures...)
}

// send takes the reminder out of the queue before it sends it, so a crash loses
// one and never repeats it. One that the service refuses goes back, and the next
// run tries again until it is too late.
func (r reminders) send(ctx context.Context, transport messaging.Transport, due *reminder, now time.Time) error {
	taken, err := r.take(ctx, due, now)
	if err != nil || !taken {
		return err
	}

	late := now.Sub(due.next)
	if late > maxLate {
		return fmt.Errorf("drop reminder %d to %s: %w", due.id, due.chat, errTooLate)
	}

	message := "⏰ "
	if late > noticed {
		message += due.next.In(due.zone).Format(dueLayout) + " "
	}

	_, err = transport.SendText(ctx, due.chat, message+mention(ctx, transport, due)+due.text)
	if err == nil {
		return nil
	}

	// A bot that is stopping still puts it back.
	return errors.Join(fmt.Errorf("send reminder %d to %s: %w", due.id, due.chat, err),
		r.putBack(context.WithoutCancel(ctx), due))
}

// take reports false when someone deleted the reminder meanwhile.
func (r reminders) take(ctx context.Context, due *reminder, now time.Time) (bool, error) {
	if due.days == 0 {
		return module.Change(ctx, r.database, `DELETE FROM assistant_reminders WHERE id = ?`, due.id)
	}

	return module.Change(ctx, r.database, `UPDATE assistant_reminders SET next_at = ? WHERE id = ?`,
		due.after(now).Unix(), due.id)
}

func (r reminders) putBack(ctx context.Context, due *reminder) error {
	_, err := module.Change(ctx, r.database, `
INSERT OR REPLACE INTO assistant_reminders (id, chat, community, person, name, text, days, zone, first_at, next_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		due.id, due.chat, due.community, due.person, due.name, due.text, due.days, due.zone.String(),
		due.first.Unix(), due.next.Unix())

	return err
}

// mention names who asked for the reminder, in a group. Someone who left gets no
// mention, and the others still get the reminder.
func mention(ctx context.Context, transport messaging.Transport, due *reminder) string {
	if due.community == "" {
		return ""
	}

	service, err := messaging.ServiceFor(transport, due.chat)
	if err != nil {
		return ""
	}

	community, ok := service.(messaging.Community)
	if !ok {
		return ""
	}

	person, err := community.FindMember(ctx, due.community, string(due.person))
	if err != nil {
		return ""
	}

	return person.Mention + " "
}

func moveReminders(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE assistant_reminders SET community = :target WHERE community = :source AND chat = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move the reminders of a chat: %w", err)
	}

	return nil
}
