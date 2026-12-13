package community

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// Times are Unix seconds.
const schema = `
CREATE TABLE IF NOT EXISTS community_settings (
    community TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY (community, key)
);

CREATE TABLE IF NOT EXISTS community_self_roles (
    community TEXT NOT NULL,
    role TEXT NOT NULL,
    PRIMARY KEY (community, role)
);

CREATE TABLE IF NOT EXISTS community_warnings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    member TEXT NOT NULL,
    moderator TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_community_warnings ON community_warnings(community, member);

CREATE TABLE IF NOT EXISTS community_posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    community TEXT NOT NULL,
    channel TEXT NOT NULL,
    schedule TEXT NOT NULL,
    text TEXT NOT NULL,
    author TEXT NOT NULL,
    next_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_community_posts_due ON community_posts(next_at);
`

// setting names a value a community changes from the chat. An unset one reads as
// "".
type setting string

const (
	welcomeText setting = "welcome_text"
	// welcomeChannel is unset while greetings go to the community's lobby.
	welcomeChannel setting = "welcome_channel"
	autoRole       setting = "auto_role"
	logChannel     setting = "log_channel"
	timezone       setting = "timezone"
)

type warning struct {
	moderator bot.Address
	reason    string
	at        time.Time
}

// post is a message the bot sends on a schedule.
type post struct {
	id        int64
	community bot.Address
	channel   bot.Address
	plan      schedule
	text      string
	author    bot.Address
	next      time.Time
}

// store keeps what each community configured. The scheduled-post job and the
// commands use it at the same time.
type store struct {
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create community tables: %w", err)
	}

	return &store{db: database}, nil
}

func (s *store) setting(ctx context.Context, community bot.Address, key setting) (string, error) {
	var value string

	err := s.db.QueryRowContext(ctx,
		`SELECT value FROM community_settings WHERE community = ? AND key = ?`, community, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read %s of community %s: %w", key, community, err)
	}

	return value, nil
}

// set changes a setting. An empty value unsets it.
func (s *store) set(ctx context.Context, community bot.Address, key setting, value string) error {
	err := writeSetting(ctx, s.db, community, key, value)
	if err != nil {
		return fmt.Errorf("save %s of community %s: %w", key, community, err)
	}

	return nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func writeSetting(ctx context.Context, database execer, community bot.Address, key setting, value string) error {
	_, err := database.ExecContext(ctx, `
		INSERT INTO community_settings (community, key, value) VALUES (?, ?, ?)
		ON CONFLICT(community, key) DO UPDATE SET value = excluded.value`, community, key, value)
	if err != nil {
		return fmt.Errorf("write setting: %w", err)
	}

	return nil
}

func (s *store) zone(ctx context.Context, community bot.Address) (*time.Location, error) {
	name, err := s.setting(ctx, community, timezone)
	if err != nil {
		return nil, err
	}

	// LoadLocation reads "" as UTC.
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("load timezone of community %s: %w", community, err)
	}

	return zone, nil
}

// setZone changes the clock the community's posts follow, from now on.
func (s *store) setZone(ctx context.Context, community bot.Address, zone *time.Location, now time.Time) (err error) {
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

	err = writeSetting(ctx, change, community, timezone, zone.String())
	if err != nil {
		return err
	}

	for i := range posts {
		planned := &posts[i]

		_, err = change.ExecContext(ctx, `UPDATE community_posts SET next_at = ? WHERE id = ?`,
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

func (s *store) addSelfRole(ctx context.Context, community, role bot.Address) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO community_self_roles (community, role) VALUES (?, ?) ON CONFLICT DO NOTHING`, community, role)
	if err != nil {
		return fmt.Errorf("add self-assigned role %s: %w", role, err)
	}

	return nil
}

// removeSelfRole reports whether role was on the list.
func (s *store) removeSelfRole(ctx context.Context, community, role bot.Address) (bool, error) {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM community_self_roles WHERE community = ? AND role = ?`, community, role)

	return changed(result, err, "remove self-assigned role")
}

func (s *store) selfRoles(ctx context.Context, community bot.Address) (roles []bot.Address, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT role FROM community_self_roles WHERE community = ? ORDER BY rowid`, community)
	if err != nil {
		return nil, fmt.Errorf("list self-assigned roles: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var role bot.Address

		err = rows.Scan(&role)
		if err != nil {
			return nil, fmt.Errorf("read self-assigned role: %w", err)
		}

		roles = append(roles, role)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list self-assigned roles: %w", err)
	}

	return roles, nil
}

func (s *store) warn(ctx context.Context, community, member bot.Address, given warning) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO community_warnings (community, member, moderator, reason, created_at)
		VALUES (?, ?, ?, ?, ?)`, community, member, given.moderator, given.reason, given.at.Unix())
	if err != nil {
		return fmt.Errorf("save warning of %s: %w", member, err)
	}

	return nil
}

// unwarn removes the member's latest warning and reports whether there was one.
func (s *store) unwarn(ctx context.Context, community, member bot.Address) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM community_warnings WHERE id =
			(SELECT MAX(id) FROM community_warnings WHERE community = ? AND member = ?)`, community, member)

	return changed(result, err, "remove warning")
}

// warnings returns the member's warnings, oldest first.
func (s *store) warnings(ctx context.Context, community, member bot.Address) (given []warning, err error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT moderator, reason, created_at FROM community_warnings
		WHERE community = ? AND member = ? ORDER BY id`, community, member)
	if err != nil {
		return nil, fmt.Errorf("list warnings of %s: %w", member, err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var (
			entry     warning
			createdAt int64
		)

		err = rows.Scan(&entry.moderator, &entry.reason, &createdAt)
		if err != nil {
			return nil, fmt.Errorf("read warning of %s: %w", member, err)
		}

		entry.at = time.Unix(createdAt, 0)
		given = append(given, entry)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list warnings of %s: %w", member, err)
	}

	return given, nil
}

func (s *store) addPost(ctx context.Context, planned post) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO community_posts (community, channel, schedule, text, author, next_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		planned.community, planned.channel, planned.plan.String(), planned.text, planned.author, planned.next.Unix())
	if err != nil {
		return 0, fmt.Errorf("save post: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read id of post: %w", err)
	}

	return id, nil
}

// removePost reports whether the community had the post.
func (s *store) removePost(ctx context.Context, community bot.Address, id int64) (bool, error) {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM community_posts WHERE community = ? AND id = ?`, community, id)

	return changed(result, err, "remove post")
}

const selectPosts = `SELECT id, community, channel, schedule, text, author, next_at FROM community_posts `

func (s *store) posts(ctx context.Context, community bot.Address) ([]post, error) {
	return s.queryPosts(ctx, selectPosts+`WHERE community = ? ORDER BY id`, community)
}

// duePosts returns every community's posts planned for now or earlier.
func (s *store) duePosts(ctx context.Context, now time.Time) ([]post, error) {
	return s.queryPosts(ctx, selectPosts+`WHERE next_at <= ? ORDER BY next_at, id`, now.Unix())
}

func (s *store) queryPosts(ctx context.Context, query string, arg any) (found []post, err error) {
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

		err = rows.Scan(&planned.id, &planned.community, &planned.channel, &plan, &planned.text, &planned.author, &next)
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

// movePost changes when the post is next due, unless something else moved or
// removed it since planned was read. It reports whether it did.
func (s *store) movePost(ctx context.Context, planned post, next time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE community_posts SET next_at = ? WHERE id = ? AND next_at = ?`,
		next.Unix(), planned.id, planned.next.Unix())

	return changed(result, err, "move post")
}

func changed(result sql.Result, err error, what string) (bool, error) {
	if err != nil {
		return false, fmt.Errorf("%s: %w", what, err)
	}

	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("%s: %w", what, err)
	}

	return count > 0, nil
}
