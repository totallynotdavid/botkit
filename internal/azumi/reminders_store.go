package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// remindersStore is the only one that reads and writes the reminders.
type remindersStore struct{ tables *tables.Store }

type reminder struct {
	chat, person, community messaging.Address
	isGroup                 bool
	name, task              string
	every                   time.Duration
	times, runs             int
	next                    time.Time
}

func reminderFrom(row *tables.Reminder) reminder {
	return reminder{
		chat: row.Chat, person: row.Person, community: row.Community, isGroup: row.IsGroup, name: row.Name, task: row.Task,
		every: time.Duration(row.Every) * time.Minute, times: row.Times, runs: row.Runs, next: time.Unix(row.NextAt, 0),
	}
}

// all lists the next one first, as the others do.
func (s remindersStore) all(ctx context.Context) ([]reminder, error) {
	rows, err := s.tables.AllReminders(ctx)

	return each(rows, reminderFrom), err
}

func (s remindersStore) of(ctx context.Context, chat messaging.Address) ([]reminder, error) {
	rows, err := s.tables.RemindersOf(ctx, chat)

	return each(rows, reminderFrom), err
}

// waiting leaves out those that run once and have started.
func (s remindersStore) waiting(ctx context.Context, chat messaging.Address) ([]reminder, error) {
	rows, err := s.tables.WaitingReminders(ctx, chat)

	return each(rows, reminderFrom), err
}

func (s remindersStore) due(ctx context.Context, now time.Time, most int) ([]reminder, error) {
	rows, err := s.tables.DueReminders(ctx, tables.DueRemindersParams{Now: now.Unix(), Most: int64(most)})

	return each(rows, reminderFrom), err
}

func (s remindersStore) count(ctx context.Context) (int, error) {
	return whole(s.tables.CountReminders(ctx))
}

// save takes the place of the reminder that the person had in the chat.
func (s remindersStore) save(ctx context.Context, one *reminder) error {
	err := s.tables.SaveReminder(ctx, tables.SaveReminderParams{
		Chat: one.chat, Person: one.person, Community: one.community, IsGroup: one.isGroup, Name: one.name, Task: one.task,
		Every: int64(one.every / time.Minute), Times: one.times, Runs: one.runs, NextAt: one.next.Unix(),
	})
	if err != nil {
		return fmt.Errorf("save a reminder: %w", err)
	}

	return nil
}

// claim writes that due has started. It reports false when someone changed or
// canceled it since it was read.
func (s remindersStore) claim(ctx context.Context, due, after *reminder, isLast bool) (bool, error) {
	if isLast {
		return changed(s.tables.StartLastReminder(ctx, tables.StartLastReminderParams{
			Chat: due.chat, Person: due.person, Due: due.next.Unix(), Task: due.task,
		}))
	}

	return changed(s.tables.StartReminder(ctx, tables.StartReminderParams{
		Runs: after.runs, NextAt: after.next.Unix(),
		Chat: due.chat, Person: due.person, Due: due.next.Unix(), Task: due.task,
	}))
}

// finish drops a reminder that has run, even when the bot is stopping. It goes by its
// time, because a reminder may set a new one for the same person as it runs.
func (s remindersStore) finish(ctx context.Context, ran *reminder) error {
	return s.tables.FinishReminder(context.WithoutCancel(ctx), tables.FinishReminderParams{
		Chat: ran.chat, Person: ran.person, NextAt: ran.next.Unix(),
	})
}

// remove reports whether the person had one.
func (s remindersStore) remove(ctx context.Context, chat, person messaging.Address) (bool, error) {
	return changed(s.tables.RemoveReminder(ctx, tables.RemoveReminderParams{Chat: chat, Person: person}))
}

// carryReminder leaves one alone that runs right now, because it would run again
// in the other chat.
func carryReminder(ctx context.Context, change *sql.Tx, trip module.Trip) error {
	queries, person := tables.New(change), messaging.Address(trip.Load)

	found, err := queries.ReminderOf(ctx, tables.ReminderOfParams{Chat: trip.From, Person: person})
	if errors.Is(err, sql.ErrNoRows) {
		return module.ErrNoLoad
	}

	if err != nil {
		return fmt.Errorf("find a reminder to carry: %w", err)
	}

	if found.Every == 0 && found.Runs > 0 {
		return messaging.Refuse("The bot is carrying it out right now.")
	}

	isTaken, err := queries.HasReminder(ctx, tables.HasReminderParams{Chat: trip.To, Person: person})
	if err != nil {
		return fmt.Errorf("look for a reminder in the other chat: %w", err)
	}

	if isTaken {
		return messaging.Refuse("This person already has a reminder in the other chat.")
	}

	if trip.IsCopy {
		return carried(queries.CopyReminder(ctx, tables.CopyReminderParams{
			Target: trip.To, Community: trip.Community, Source: trip.From, Person: person,
		}))
	}

	return carried(queries.MoveReminder(ctx, tables.MoveReminderParams{
		Target: trip.To, Community: trip.Community, Source: trip.From, Person: person,
	}))
}

func moveReminders(ctx context.Context, change *sql.Tx, move module.Move) error {
	err := tables.New(change).MoveReminders(ctx, tables.MoveRemindersParams{
		Target: move.To, Source: move.From, Chat: move.Chat,
	})
	if err != nil {
		return fmt.Errorf("move the reminders of a chat: %w", err)
	}

	return nil
}

func deleteReminders(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).RemoveRemindersOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("delete the reminders of a chat: %w", err)
	}

	return nil
}
