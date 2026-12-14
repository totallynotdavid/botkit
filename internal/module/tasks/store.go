package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// Times are Unix seconds. The author is empty for a task another program sent,
// and done_at is NULL while a task is open.
const schema = `
CREATE TABLE IF NOT EXISTS tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    channel TEXT NOT NULL,
    assignee TEXT NOT NULL,
    assignee_name TEXT NOT NULL,
    author TEXT NOT NULL,
    text TEXT NOT NULL,
    done_at INTEGER
);

CREATE INDEX IF NOT EXISTS idx_tasks_open ON tasks(community) WHERE done_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_tasks_assignee ON tasks(assignee) WHERE done_at IS NULL;

CREATE TABLE IF NOT EXISTS task_channels (
    channel TEXT PRIMARY KEY,
    community TEXT NOT NULL
);
`

const columns = `id, community, channel, assignee, assignee_name, author, text, done_at`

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
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create tasks tables: %w", err)
	}

	return &store{db: database}, nil
}

func (s *store) add(ctx context.Context, given *task) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO tasks (community, channel, assignee, assignee_name, author, text) VALUES (?, ?, ?, ?, ?, ?)`,
		given.community, given.channel, given.assignee, given.name, given.author, given.text)
	if err != nil {
		return 0, fmt.Errorf("save task: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read id of task: %w", err)
	}

	return id, nil
}

func (s *store) remove(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("remove task %d: %w", id, err)
	}

	return nil
}

// finish reports whether the task was open.
func (s *store) finish(ctx context.Context, id int64, now time.Time) (bool, error) {
	finished, err := sqlite.Change(ctx, s.db, `UPDATE tasks SET done_at = ? WHERE id = ? AND done_at IS NULL`, now.Unix(), id)
	if err != nil {
		return false, fmt.Errorf("finish task %d: %w", id, err)
	}

	return finished, nil
}

// find returns the task with that id, open or not, or none.
func (s *store) find(ctx context.Context, id int64) ([]task, error) {
	return s.query(ctx, `SELECT `+columns+` FROM tasks WHERE id = ?`, id)
}

// openIn returns the open tasks of community, oldest first.
func (s *store) openIn(ctx context.Context, community messaging.Address) ([]task, error) {
	return s.query(ctx, `SELECT `+columns+` FROM tasks WHERE community = ? AND done_at IS NULL ORDER BY id`, community)
}

// openOf returns the open tasks of any of accounts, oldest first.
func (s *store) openOf(ctx context.Context, accounts []messaging.Address) ([]task, error) {
	list, err := json.Marshal(accounts)
	if err != nil {
		return nil, fmt.Errorf("encode accounts: %w", err)
	}

	return s.query(ctx, `
		SELECT `+columns+` FROM tasks
		WHERE assignee IN (SELECT value FROM json_each(?)) AND done_at IS NULL ORDER BY id`, string(list))
}

func (s *store) query(ctx context.Context, query string, args ...any) (found []task, err error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var (
			each     task
			finished sql.NullInt64
		)

		err = rows.Scan(&each.id, &each.community, &each.channel, &each.assignee, &each.name, &each.author, &each.text, &finished)
		if err != nil {
			return nil, fmt.Errorf("read task: %w", err)
		}

		if finished.Valid {
			each.finished = time.Unix(finished.Int64, 0)
		}

		found = append(found, each)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}

	return found, nil
}

// accept lets other programs give tasks in channel.
func (s *store) accept(ctx context.Context, channel, community messaging.Address) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO task_channels (channel, community) VALUES (?, ?) ON CONFLICT(channel) DO NOTHING`, channel, community)
	if err != nil {
		return fmt.Errorf("accept tasks in %s: %w", channel, err)
	}

	return nil
}

// refuse takes back accept.
func (s *store) refuse(ctx context.Context, channel messaging.Address) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM task_channels WHERE channel = ?`, channel)
	if err != nil {
		return fmt.Errorf("refuse tasks in %s: %w", channel, err)
	}

	return nil
}

// accepting returns the community of channel, or "" where other programs may
// not give tasks.
func (s *store) accepting(ctx context.Context, channel messaging.Address) (messaging.Address, error) {
	var community messaging.Address

	err := s.db.QueryRowContext(ctx, `SELECT community FROM task_channels WHERE channel = ?`, channel).Scan(&community)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("find channel %s: %w", channel, err)
	}

	return community, nil
}
