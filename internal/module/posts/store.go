package posts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

// Times are Unix seconds. A place is empty for a post to the chat it was planned
// in.
const schema = `
CREATE TABLE IF NOT EXISTS posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    channel TEXT NOT NULL,
    place TEXT NOT NULL DEFAULT '',
    schedule TEXT NOT NULL,
    text TEXT NOT NULL,
    author TEXT NOT NULL,
    next_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_posts_due ON posts(next_at);

CREATE TABLE IF NOT EXISTS post_zones (
    community TEXT PRIMARY KEY,
    zone TEXT NOT NULL
);
`

// post is a message the bot sends on a schedule.
type post struct {
	id        int64
	community messaging.Address
	channel   messaging.Address
	// place is how a person reads channel.
	place  string
	plan   schedule
	text   string
	author messaging.Address
	next   time.Time
}

// placeFrom names where the post goes for a person in chat.
func (p *post) placeFrom(chat messaging.Address) string {
	switch {
	case p.channel == chat:
		return "this chat"
	case p.place == "":
		return "another chat"
	default:
		return p.place
	}
}

// store keeps the posts and the clock they follow. The job and the commands use
// it at the same time.
type store struct {
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create posts tables: %w", err)
	}

	// Databases of v0.0.1 have the table without it.
	err = sqlite.AddColumn(ctx, database, "posts", "place", "TEXT NOT NULL DEFAULT ''")
	if err != nil {
		return nil, fmt.Errorf("update posts table: %w", err)
	}

	return &store{db: database}, nil
}

// zone is UTC until the community sets one.
func (s *store) zone(ctx context.Context, community messaging.Address) (*time.Location, error) {
	zone, set, err := s.chosenZone(ctx, community)
	if err != nil || set {
		return zone, err
	}

	return time.UTC, nil
}

func (s *store) chosenZone(ctx context.Context, community messaging.Address) (zone *time.Location, set bool, err error) {
	var name string

	err = s.db.QueryRowContext(ctx, `SELECT zone FROM post_zones WHERE community = ?`, community).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, fmt.Errorf("read timezone of community %s: %w", community, err)
	}

	zone, err = time.LoadLocation(name)
	if err != nil {
		return nil, false, fmt.Errorf("load timezone of community %s: %w", community, err)
	}

	return zone, true, nil
}

// setZone changes the clock the community's posts follow, from now on.
func (s *store) setZone(ctx context.Context, community messaging.Address, zone *time.Location, now time.Time) (err error) {
	posts, err := s.posts(ctx, community)
	if err != nil {
		return err
	}

	change, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin timezone change: %w", err)
	}

	defer func() {
		if err != nil {
			err = errors.Join(err, change.Rollback())
		}
	}()

	_, err = change.ExecContext(ctx, `
		INSERT INTO post_zones (community, zone) VALUES (?, ?)
		ON CONFLICT(community) DO UPDATE SET zone = excluded.zone`, community, zone.String())
	if err != nil {
		return fmt.Errorf("save timezone of community %s: %w", community, err)
	}

	for i := range posts {
		planned := &posts[i]

		_, err = change.ExecContext(ctx, `UPDATE posts SET next_at = ? WHERE id = ?`,
			planned.plan.next(now, zone).Unix(), planned.id)
		if err != nil {
			return fmt.Errorf("move post %d: %w", planned.id, err)
		}
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("commit timezone change: %w", err)
	}

	return nil
}

func (s *store) add(ctx context.Context, planned post) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO posts (community, channel, place, schedule, text, author, next_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		planned.community, planned.channel, planned.place, planned.plan.String(), planned.text, planned.author,
		planned.next.Unix())
	if err != nil {
		return 0, fmt.Errorf("save post: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read id of post: %w", err)
	}

	return id, nil
}

// remove reports whether the community had the post.
func (s *store) remove(ctx context.Context, community messaging.Address, id int64) (bool, error) {
	removed, err := sqlite.Change(ctx, s.db, `DELETE FROM posts WHERE community = ? AND id = ?`, community, id)
	if err != nil {
		return false, fmt.Errorf("remove post %d: %w", id, err)
	}

	return removed, nil
}

const selectPosts = `SELECT id, community, channel, place, schedule, text, author, next_at FROM posts `

func (s *store) posts(ctx context.Context, community messaging.Address) ([]post, error) {
	return s.query(ctx, selectPosts+`WHERE community = ? ORDER BY id`, community)
}

// due returns every community's posts planned for now or earlier.
func (s *store) due(ctx context.Context, now time.Time) ([]post, error) {
	return s.query(ctx, selectPosts+`WHERE next_at <= ? ORDER BY next_at, id`, now.Unix())
}

func (s *store) query(ctx context.Context, query string, arg any) (found []post, err error) {
	rows, err := s.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("list posts: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var (
			planned post
			plan    string
			next    int64
		)

		err = rows.Scan(&planned.id, &planned.community, &planned.channel, &planned.place, &plan, &planned.text,
			&planned.author, &next)
		if err != nil {
			return nil, fmt.Errorf("read post: %w", err)
		}

		planned.next = time.Unix(next, 0)

		planned.plan, _, err = parseSchedule(plan)
		if err != nil {
			return nil, fmt.Errorf("read schedule of post %d: %w", planned.id, err)
		}

		found = append(found, planned)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list posts: %w", err)
	}

	return found, nil
}

// move changes when the post is next due, unless something else moved or
// removed it since planned was read. It reports whether it did.
func (s *store) move(ctx context.Context, planned post, next time.Time) (bool, error) {
	moved, err := sqlite.Change(ctx, s.db, `UPDATE posts SET next_at = ? WHERE id = ? AND next_at = ?`,
		next.Unix(), planned.id, planned.next.Unix())
	if err != nil {
		return false, fmt.Errorf("move post %d: %w", planned.id, err)
	}

	return moved, nil
}
