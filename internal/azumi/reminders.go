package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	remindersFeature = "reminders"
	titleReminders   = "Reminders"

	lookEvery = 30 * time.Second
	// atOnce keeps one look from holding the next one up for long.
	atOnce = 5

	// lease is how long a reminder that runs once waits before it runs again when it
	// failed. It is longer than an answer may take.
	lease    = 10 * time.Minute
	maxTries = 3

	minTask  = 3
	minEvery = 5
	maxTimes = 10_000
	maxAhead = 5 * 366 * 24 * time.Hour
	// slack forgives a time that passed while the model was thinking.
	slack = time.Minute

	localTime = "2006-01-02 15:04"
)

// A person has one reminder in a chat. every is minutes, or 0 for one that runs
// once, and runs counts how often it has started. Times are Unix seconds.
const remindersSchema = `
CREATE TABLE IF NOT EXISTS azumi_reminders (
    chat TEXT NOT NULL,
    person TEXT NOT NULL,
    community TEXT NOT NULL,
    is_group INTEGER NOT NULL,
    name TEXT NOT NULL,
    task TEXT NOT NULL,
    every INTEGER NOT NULL,
    times INTEGER NOT NULL,
    runs INTEGER NOT NULL,
    next_at INTEGER NOT NULL,
    PRIMARY KEY (chat, person)
);
CREATE INDEX IF NOT EXISTS azumi_reminders_next ON azumi_reminders (next_at);
`

const remindersGuide = `Reminders:
- A reminder is an instruction to yourself. When it is due you carry it out with all your tools, so it can be "tell Ana to call the bank" as well as "look up the weather and say whether to take an umbrella".
- Each person has one reminder in a chat, and a new one takes its place. Say so when that drops a reminder that they still have.
- People change and cancel only their own.
- When the time is not clear, ask before you set it.`

type reminder struct {
	chat, person, community messaging.Address
	isGroup                 bool
	name, task              string
	every                   time.Duration
	times, runs             int
	next                    time.Time
}

// often says how the reminder repeats, or nothing for one that runs once.
func (r *reminder) often() string {
	if r.every == 0 {
		return ""
	}

	often := "every " + period(r.every)
	if r.times < maxTimes {
		often += ", " + counted(r.times-r.runs, "time") + " more"
	}

	return often
}

// period words length in the largest unit that fits it exactly: "day", "2 hours"
// or "90 minutes".
func period(length time.Duration) string {
	unit, name := time.Minute, "minute"

	switch {
	case length%day == 0:
		unit, name = day, "day"
	case length%time.Hour == 0:
		unit, name = time.Hour, "hour"
	}

	if length == unit {
		return name
	}

	return counted(int(length/unit), name)
}

// started is the reminder once it has begun to run at now, and whether that was
// its last run.
func (r *reminder) started(now time.Time) (reminder, bool) {
	after := *r
	after.runs++

	if r.every == 0 {
		after.next = now.Add(lease)

		return after, after.runs >= maxTries
	}

	// It keeps to its times, however late this run is.
	late := now.Sub(r.next)
	after.next = now.Add(r.every - late%r.every)

	return after, after.runs >= r.times
}

type reminders struct {
	database *sql.DB
	zone     *time.Location
	// carryOut does what a reminder says. It reports false when that failed before
	// anyone could notice, so that trying again repeats nothing.
	carryOut func(ctx context.Context, transport messaging.Transport, due *reminder, now time.Time) bool
}

func (r reminders) module() module.Module {
	return module.Module{
		Name: remindersFeature, About: "Does later what someone asks for now, once or again and again.",
		Guide: remindersGuide, Knows: r.known, Tools: r.tools(), Page: r.page(),
		Jobs:   []module.Job{{Name: "carry out reminders", Every: lookEvery, Run: r.run}},
		OnMove: moveReminders, OnDelete: deleteReminders,
		Glance:  counts(r.database, titleReminders, `azumi_reminders`),
		Carries: []module.Cargo{{Title: titleReminders, List: r.loads, Carry: carryReminder}},
	}
}

// wanted is a reminder as the model asks for it.
type wanted struct {
	Task    string `about:"What to do then, as an instruction to yourself that makes sense on its own"`
	At      string `about:"When, in the time zone of the chat, such as 2026-05-31 18:30. Leave it out when you give minutes" optional:"true"`
	Minutes int    `about:"In how many minutes, instead of at"                                                               optional:"true"`
	Every   int    `about:"Repeat it every so many minutes, at least 5. 1440 is a day"                                       optional:"true"`
	Times   int    `about:"How many times in all, for one that repeats. Leave it out for no end"                             optional:"true"`
}

func (r reminders) tools() []module.Tool {
	return []module.Tool{{
		Name:        "set_reminder",
		Description: "Set the reminder of the person who asks, in place of the one they have in this chat.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked wanted) (string, error) {
			return r.set(ctx, req.Message, asked)
		}),
	}, {
		Name:        "cancel_reminder",
		Description: "Cancel the reminder that the person who asks has in this chat.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, _ struct{}) (string, error) {
			isDropped, err := r.drop(ctx, req.Message.Chat, req.Message.User)
			if err == nil && !isDropped {
				return "", messaging.Refuse("They have no reminder in this chat.")
			}

			return "Canceled.", err
		}),
	}}
}

func (r reminders) set(ctx context.Context, msg messaging.Message, asked wanted) (string, error) {
	next, err := asked.check(msg.Time, r.zone)
	if err != nil {
		return "", err
	}

	planned := reminder{
		every: time.Duration(asked.Every) * time.Minute, times: asked.Times, next: next,
	}
	if planned.times == 0 {
		planned.times = maxTimes
	}

	_, err = r.database.ExecContext(ctx, `
INSERT OR REPLACE INTO azumi_reminders (chat, person, community, is_group, name, task, every, times, runs, next_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
		msg.Chat, msg.User, msg.Community, msg.Group, module.Preview(msg.PushName), strings.TrimSpace(asked.Task),
		asked.Every, planned.times, next.Unix())
	if err != nil {
		return "", fmt.Errorf("save a reminder: %w", err)
	}

	said := "Set for " + next.In(r.zone).Format(ai.Moment)
	if often := planned.often(); often != "" {
		said += ", " + often
	}

	return said + ".", nil
}

// check refuses what cannot be planned, and returns when it is first due.
func (w wanted) check(now time.Time, zone *time.Location) (time.Time, error) {
	if utf8.RuneCountInString(strings.TrimSpace(w.Task)) < minTask {
		return time.Time{}, messaging.Refuse("Say what to do then.")
	}

	err := module.CheckLength(w.Task)
	if err != nil {
		return time.Time{}, err
	}

	if w.Every != 0 && (w.Every < minEvery || time.Duration(w.Every) > maxAhead/time.Minute) {
		return time.Time{}, messaging.Refuse("A reminder repeats every %d minutes or more, and within 5 years.", minEvery)
	}

	if w.Times < 0 || w.Times > maxTimes || w.Times > 0 && w.Every == 0 {
		return time.Time{}, messaging.Refuse("times goes from 1 to %d, and only with every.", maxTimes)
	}

	return w.first(now, zone)
}

func (w wanted) first(now time.Time, zone *time.Location) (time.Time, error) {
	if (w.At == "") == (w.Minutes == 0) {
		return time.Time{}, messaging.Refuse("Give either at or minutes.")
	}

	if w.At == "" {
		if w.Minutes < 0 || time.Duration(w.Minutes) > maxAhead/time.Minute {
			return time.Time{}, messaging.Refuse("minutes is 1 or more, and within 5 years.")
		}

		return now.Add(time.Duration(w.Minutes) * time.Minute), nil
	}

	due, err := parseTime(w.At, zone)

	switch {
	case err != nil:
		return time.Time{}, messaging.Refuse("Write the time as in 2026-05-31 18:30.")
	case due.Before(now.Add(-slack)):
		return time.Time{}, messaging.Refuse("That time has passed. It is %s now.", now.In(zone).Format(ai.Moment))
	case due.After(now.Add(maxAhead)):
		return time.Time{}, messaging.Refuse("That is more than 5 years away.")
	default:
		return due, nil
	}
}

// parseTime reads a time in zone, or one that names its own offset.
func parseTime(written string, zone *time.Location) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, written)
	if err == nil {
		return at, nil
	}

	return time.ParseInLocation(localTime, strings.Replace(written, "T", " ", 1), zone)
}

// known is what the model reads of the reminders of chat with each question. One
// that has started and does not repeat is what the model is doing right now.
func (r reminders) known(ctx context.Context, chat messaging.Address) (string, error) {
	planned, err := r.query(ctx, `WHERE chat = ? AND (every > 0 OR runs = 0) ORDER BY next_at, person`, chat)
	if err != nil {
		return "", err
	}

	if len(planned) == 0 {
		return "No reminder is set in this chat.", nil
	}

	lines := []string{"The reminders of this chat:"}

	for index := range planned {
		one := &planned[index]
		line := fmt.Sprintf("- of %s, for %s", one.name, one.next.In(r.zone).Format(ai.Moment))

		if often := one.often(); often != "" {
			line += ", " + often
		}

		lines = append(lines, line+": "+one.task)
	}

	return strings.Join(lines, "\n"), nil
}

// run carries out what is due, one after another.
func (r reminders) run(ctx context.Context, transport messaging.Transport, now time.Time) error {
	due, err := r.query(ctx, `WHERE next_at <= ? ORDER BY next_at, chat, person LIMIT ?`, now.Unix(), atOnce)
	if err != nil {
		return err
	}

	for index := range due {
		// A bot that stops fails here before it claims the next one, which is then
		// still due after the restart.
		err := r.runOne(ctx, transport, &due[index], now)
		if err != nil {
			return err
		}
	}

	return nil
}

func (r reminders) runOne(ctx context.Context, transport messaging.Transport, due *reminder, now time.Time) error {
	after, isLast := due.started(now)

	// Before it runs, so that a crash cannot make it run without end.
	isClaimed, err := r.claim(ctx, due, &after, isLast)
	if err != nil || !isClaimed {
		return err
	}

	isCarriedOut := r.carryOut(ctx, transport, due, now)
	if !isCarriedOut || due.every > 0 || isLast {
		return nil
	}

	// By its time, because it may have set a new reminder as it ran.
	_, err = module.Change(context.WithoutCancel(ctx), r.database,
		`DELETE FROM azumi_reminders WHERE chat = ? AND person = ? AND next_at = ?`, due.chat, due.person, after.next.Unix())

	return err
}

// claim writes that due has started. It reports false when someone changed or
// canceled it since it was read.
func (r reminders) claim(ctx context.Context, due, after *reminder, isLast bool) (bool, error) {
	const same = ` WHERE chat = ? AND person = ? AND next_at = ? AND task = ?`

	if isLast {
		return module.Change(ctx, r.database, `DELETE FROM azumi_reminders`+same,
			due.chat, due.person, due.next.Unix(), due.task)
	}

	return module.Change(ctx, r.database, `UPDATE azumi_reminders SET runs = ?, next_at = ?`+same,
		after.runs, after.next.Unix(), due.chat, due.person, due.next.Unix(), due.task)
}

func (r reminders) drop(ctx context.Context, chat, person messaging.Address) (bool, error) {
	return module.Change(ctx, r.database, `DELETE FROM azumi_reminders WHERE chat = ? AND person = ?`, chat, person)
}

func (r reminders) query(ctx context.Context, which string, args ...any) ([]reminder, error) {
	return module.Read(ctx, r.database, func(rows *sql.Rows) (reminder, error) {
		var (
			one           reminder
			minutes, next int64
		)

		err := rows.Scan(&one.chat, &one.person, &one.community, &one.isGroup, &one.name, &one.task,
			&minutes, &one.times, &one.runs, &next)
		one.every, one.next = time.Duration(minutes)*time.Minute, time.Unix(next, 0)

		return one, err
	}, `SELECT chat, person, community, is_group, name, task, every, times, runs, next_at FROM azumi_reminders `+which, args...)
}

func (r reminders) loads(ctx context.Context, chat messaging.Address) ([]module.Load, error) {
	planned, err := r.query(ctx, `WHERE chat = ? ORDER BY next_at, person`, chat)
	loads := make([]module.Load, 0, len(planned))

	for index := range planned {
		one := &planned[index]
		detail := one.name

		if often := one.often(); often != "" {
			detail += ", " + often
		}

		loads = append(loads, module.Load{ID: string(one.person), Label: one.task, Detail: detail, At: one.next})
	}

	return loads, err
}

// carryReminder leaves one alone that runs right now, because it would run again
// in the other chat.
func carryReminder(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	var isRunning, isTaken bool

	err := change.QueryRowContext(ctx, `
SELECT every = 0 AND runs > 0, EXISTS (SELECT 1 FROM azumi_reminders WHERE chat = :target AND person = :person)
FROM azumi_reminders WHERE chat = :source AND person = :person`,
		sql.Named("source", trip.From), sql.Named("target", trip.To), sql.Named("person", trip.Load)).Scan(&isRunning, &isTaken)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return module.ErrNoLoad
	case err != nil:
		return fmt.Errorf("find a reminder to carry: %w", err)
	case isRunning:
		return messaging.Refuse("The bot is carrying it out right now.")
	case isTaken:
		return messaging.Refuse("This person already has a reminder in the other chat.")
	}

	query := `UPDATE azumi_reminders SET chat = ?, community = ?, is_group = 1 WHERE chat = ? AND person = ?`
	if trip.IsCopy {
		query = `INSERT INTO azumi_reminders (chat, community, is_group, person, name, task, every, times, runs, next_at)
SELECT ?, ?, 1, person, name, task, every, times, runs, next_at FROM azumi_reminders WHERE chat = ? AND person = ?`
	}

	return module.CarryRow(ctx, change, query, trip.To, trip.Community, trip.From, trip.Load)
}

func moveReminders(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE azumi_reminders SET community = :target WHERE community = :source AND chat = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move the reminders of a chat: %w", err)
	}

	return nil
}

func deleteReminders(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_reminders WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the reminders of a chat: %w", err)
	}

	return nil
}

func (r reminders) page() []module.Section {
	return []module.Section{{
		Title: titleReminders,
		About: "What the bot will do, the next one first. While reminders are off, those that come due wait.",
		Read:  r.read,
		RowActions: []module.Action{{
			Label: "Cancel", Confirm: "Cancel this reminder?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
				chat, person, _ := strings.Cut(row, " ")
				_, err := r.drop(ctx, messaging.Address(chat), messaging.Address(person))

				return "Canceled.", err
			}),
		}},
	}}
}

func (r reminders) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	planned, err := r.query(ctx, `ORDER BY next_at, chat, person`)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Task", "Of", columnChat, "Next", "Repeats", "Runs"}, Empty: "No reminders.",
	}

	for index := range planned {
		one := &planned[index]
		content.Rows = append(content.Rows, module.Row{
			ID:    string(one.chat) + " " + string(one.person),
			Cells: []any{one.task, one.name, visit.Chat(ctx, one.chat), one.next, one.often(), one.runs},
		})
	}

	return content, nil
}
