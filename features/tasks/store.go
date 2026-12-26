package tasks

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/tasks/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// task is something one member has to do.
type task struct {
	id        int64
	community messaging.Address
	// channel is where the task was given.
	channel  messaging.Address
	assignee messaging.Address
	name     string
	// author is "" for a task another program sent.
	author messaging.Address
	text   string
	// finished is zero while the task is open.
	finished time.Time
}

type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create tasks tables: %w", err)
	}

	return &store{queries: tables.New(database)}, nil
}

func (s *store) add(ctx context.Context, given *task) (int64, error) {
	number, err := s.queries.AddTask(ctx, tables.AddTaskParams{
		Community: given.community, Channel: given.channel, Assignee: given.assignee, AssigneeName: given.name,
		Author: given.author, Text: given.text,
	})
	if err != nil {
		return 0, fmt.Errorf("save task: %w", err)
	}

	return number, nil
}

func (s *store) remove(ctx context.Context, id int64) error {
	err := s.queries.RemoveTask(ctx, id)
	if err != nil {
		return fmt.Errorf("remove task %d: %w", id, err)
	}

	return nil
}

// finish reports whether the task was open.
func (s *store) finish(ctx context.Context, id int64, now time.Time) (bool, error) {
	finished, err := s.queries.FinishTask(ctx, tables.FinishTaskParams{ID: id, Now: now.Unix()})
	if err != nil {
		return false, fmt.Errorf("finish task %d: %w", id, err)
	}

	return finished > 0, nil
}

// find returns the task with that id, open or not, or none.
func (s *store) find(ctx context.Context, id int64) ([]task, error) {
	rows, err := s.queries.TaskWith(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read task %d: %w", id, err)
	}

	return tasksFrom(rows), nil
}

// openIn returns the open tasks of community, oldest first.
func (s *store) openIn(ctx context.Context, community messaging.Address) ([]task, error) {
	rows, err := s.queries.OpenTasksIn(ctx, community)
	if err != nil {
		return nil, fmt.Errorf("read tasks in %s: %w", community, err)
	}

	return tasksFrom(rows), nil
}

// openOf returns the open tasks of any of accounts, oldest first.
func (s *store) openOf(ctx context.Context, accounts []messaging.Address) ([]task, error) {
	list, err := json.Marshal(accounts)
	if err != nil {
		return nil, fmt.Errorf("encode accounts: %w", err)
	}

	rows, err := s.queries.OpenTasksOf(ctx, string(list))
	if err != nil {
		return nil, fmt.Errorf("read tasks of a person: %w", err)
	}

	return tasksFrom(rows), nil
}

func tasksFrom(rows []tables.Task) []task {
	found := make([]task, 0, len(rows))

	for i := range rows {
		row := &rows[i]
		each := task{
			id: row.ID, community: row.Community, channel: row.Channel, assignee: row.Assignee,
			name: row.AssigneeName, author: row.Author, text: row.Text,
		}

		if row.DoneAt.Valid {
			each.finished = time.Unix(row.DoneAt.Int64, 0)
		}

		found = append(found, each)
	}

	return found
}

// accept lets other programs give tasks in channel.
func (s *store) accept(ctx context.Context, channel, community messaging.Address) error {
	err := s.queries.AcceptIn(ctx, tables.AcceptInParams{Channel: channel, Community: community})
	if err != nil {
		return fmt.Errorf("accept tasks in %s: %w", channel, err)
	}

	return nil
}

// refuse takes back accept.
func (s *store) refuse(ctx context.Context, channel messaging.Address) error {
	err := s.queries.RefuseIn(ctx, channel)
	if err != nil {
		return fmt.Errorf("refuse tasks in %s: %w", channel, err)
	}

	return nil
}

// accepting returns the community of channel, or "" where other programs may
// not give tasks.
func (s *store) accepting(ctx context.Context, channel messaging.Address) (messaging.Address, error) {
	community, err := s.queries.CommunityOf(ctx, channel)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("find channel %s: %w", channel, err)
	}

	return community, nil
}

// follow keeps the tasks given in a chat, and its leave to receive them over
// HTTP, where the chat now is.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	queries := tables.New(change)

	err := errors.Join(
		queries.MoveTasks(ctx, tables.MoveTasksParams{Target: move.To, Source: move.From, Chat: move.Chat}),
		queries.MoveChannels(ctx, tables.MoveChannelsParams{Target: move.To, Source: move.From, Chat: move.Chat}))
	if err != nil {
		return fmt.Errorf("move tasks: %w", err)
	}

	return nil
}

// refuseIn takes back the leave of a deleted channel to receive tasks over HTTP.
// The tasks given there stay, because people still have to do them.
func refuseIn(ctx context.Context, change *sql.Tx, channel messaging.Address) error {
	err := tables.New(change).RefuseIn(ctx, channel)
	if err != nil {
		return fmt.Errorf("refuse tasks in a deleted channel: %w", err)
	}

	return nil
}
