package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// Times are Unix seconds. An event's number is never used again, so an old
// announcement cannot answer a new event. An answer belongs to an account, and
// a new one replaces it under a higher id: the newest of a person's accounts is
// the one that counts. chat is where they wrote it and mention is how to name
// them there.
const schema = `
CREATE TABLE IF NOT EXISTS events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    title TEXT NOT NULL,
    zone TEXT NOT NULL,
    starts_at INTEGER NOT NULL,
    remind_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS event_answers (
    id INTEGER PRIMARY KEY,
    event INTEGER NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    address TEXT NOT NULL,
    chat TEXT NOT NULL,
    mention TEXT NOT NULL,
    going INTEGER NOT NULL,
    reminded INTEGER NOT NULL,
    UNIQUE (event, address)
);
`

const selectEvents = `SELECT id, community, title, zone, starts_at, remind_at FROM events`

type event struct {
	id        int64
	community messaging.Address
	title     string
	start     time.Time
	remind    time.Time
}

type answer struct {
	id       int64
	event    int64
	address  messaging.Address
	chat     messaging.Address
	mention  string
	going    bool
	reminded bool
}

type store struct {
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create event tables: %w", err)
	}

	return &store{db: database}, nil
}

func (s *store) add(ctx context.Context, made event) (int64, error) {
	var number int64

	err := s.db.QueryRowContext(ctx, `
		INSERT INTO events (community, title, zone, starts_at, remind_at) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		made.community, made.title, made.start.Location().String(), made.start.Unix(), made.remind.Unix()).Scan(&number)
	if err != nil {
		return 0, fmt.Errorf("add event in %s: %w", made.community, err)
	}

	return number, nil
}

func (s *store) remove(ctx context.Context, number int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE id = ?`, number)
	if err != nil {
		return fmt.Errorf("remove event %d: %w", number, err)
	}

	return nil
}

// forget removes the events that started before then.
func (s *store) forget(ctx context.Context, then time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE starts_at < ?`, then.Unix())
	if err != nil {
		return fmt.Errorf("remove past events: %w", err)
	}

	return nil
}

// upcoming returns the events of communities that start after now, the first
// one first.
func (s *store) upcoming(ctx context.Context, communities []messaging.Address, now time.Time) ([]event, error) {
	list, err := json.Marshal(communities)
	if err != nil {
		return nil, fmt.Errorf("list communities: %w", err)
	}

	return s.events(ctx, selectEvents+`
		WHERE starts_at > ? AND community IN (SELECT value FROM json_each(?)) ORDER BY starts_at, id`,
		now.Unix(), string(list))
}

// due returns the events whose reminder has come.
func (s *store) due(ctx context.Context, now time.Time) ([]event, error) {
	return s.events(ctx, selectEvents+` WHERE remind_at <= ? ORDER BY starts_at, id`, now.Unix())
}

func (s *store) events(ctx context.Context, query string, args ...any) (found []event, err error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var (
			each          event
			name          string
			start, remind int64
		)

		err = rows.Scan(&each.id, &each.community, &each.title, &name, &start, &remind)
		if err != nil {
			return nil, fmt.Errorf("read event: %w", err)
		}

		zone, loadErr := time.LoadLocation(name)
		if loadErr != nil {
			return nil, fmt.Errorf("load timezone of event %d: %w", each.id, loadErr)
		}

		each.start, each.remind = time.Unix(start, 0).In(zone), time.Unix(remind, 0)
		found = append(found, each)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}

	return found, nil
}

func (s *store) answer(ctx context.Context, given answer) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO event_answers (event, address, chat, mention, going, reminded)
		VALUES (?, ?, ?, ?, ?, ?)`,
		given.event, given.address, given.chat, given.mention, given.going, given.reminded)
	if err != nil {
		return fmt.Errorf("save the answer of %s to event %d: %w", given.address, given.event, err)
	}

	return nil
}

// answers returns what every account answered to an event, oldest first.
func (s *store) answers(ctx context.Context, number int64) (given []answer, err error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, event, address, chat, mention, going, reminded FROM event_answers WHERE event = ? ORDER BY id`, number)
	if err != nil {
		return nil, fmt.Errorf("list answers to event %d: %w", number, err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var each answer

		err = rows.Scan(&each.id, &each.event, &each.address, &each.chat, &each.mention, &each.going, &each.reminded)
		if err != nil {
			return nil, fmt.Errorf("read answer to event %d: %w", number, err)
		}

		given = append(given, each)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list answers to event %d: %w", number, err)
	}

	return given, nil
}

// markReminded reports whether the answer still stood as it was.
func (s *store) markReminded(ctx context.Context, number int64, reminded bool) (bool, error) {
	changed, err := sqlite.Change(ctx, s.db,
		`UPDATE event_answers SET reminded = ? WHERE id = ? AND reminded <> ?`, reminded, number, reminded)
	if err != nil {
		return false, fmt.Errorf("mark answer %d: %w", number, err)
	}

	return changed, nil
}

// follow keeps the events of a group that was a community of its own when it
// joins another. What a community planned stays there when a chat leaves it.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE events SET community = :target WHERE community = :source AND :source = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move events: %w", err)
	}

	return nil
}
