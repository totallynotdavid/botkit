package spam

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// spam_newcomers holds the members who joined while the bot watched, with how
// many of their messages it let through.
const schema = `
CREATE TABLE IF NOT EXISTS spam_newcomers (
    community TEXT NOT NULL,
    user TEXT NOT NULL,
    kept INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (community, user)
);
CREATE TABLE IF NOT EXISTS spam_removed (
    id INTEGER PRIMARY KEY,
    community TEXT NOT NULL,
    user TEXT NOT NULL,
    name TEXT NOT NULL,
    reason TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS spam_samples (
    community TEXT NOT NULL,
    text TEXT NOT NULL,
    PRIMARY KEY (community, text)
);
CREATE TABLE IF NOT EXISTS spam_words (
    community TEXT NOT NULL,
    word TEXT NOT NULL,
    PRIMARY KEY (community, word)
);
`

type store struct {
	db *sql.DB
}

// removal is one message removed as spam.
type removal struct {
	id              int64
	community, user messaging.Address
	name, reason    string
	text            string
	at              time.Time
}

func openStore(ctx context.Context, database *sql.DB) (store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return store{}, fmt.Errorf("create spam tables: %w", err)
	}

	return store{db: database}, nil
}

func (s store) write(ctx context.Context, query string, args ...any) error {
	_, err := module.Change(ctx, s.db, query, args...)

	return err
}

// has reports whether query, which counts rows, finds any.
func (s store) has(ctx context.Context, query string, args ...any) (bool, error) {
	var count int

	err := s.db.QueryRowContext(ctx, query, args...).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("read: %w", err)
	}

	return count > 0, nil
}

func (s store) join(ctx context.Context, community, user messaging.Address) error {
	return s.write(ctx, `INSERT INTO spam_newcomers (community, user) VALUES (?, ?)
		ON CONFLICT(community, user) DO UPDATE SET kept = 0`, community, user)
}

func (s store) keep(ctx context.Context, community, user messaging.Address) error {
	return s.write(ctx, `UPDATE spam_newcomers SET kept = kept + 1 WHERE community = ? AND user = ? AND kept < ?`,
		community, user, newcomerMessages)
}

func (s store) isNewcomer(ctx context.Context, community, user messaging.Address) (bool, error) {
	return s.has(ctx, `SELECT COUNT(*) FROM spam_newcomers WHERE community = ? AND user = ? AND kept < ?`,
		community, user, newcomerMessages)
}

func (s store) record(ctx context.Context, entry removal) error {
	return s.write(ctx, `INSERT INTO spam_removed (community, user, name, reason, text, at)
		VALUES (?, ?, ?, ?, substr(?, 1, 200), ?)`,
		entry.community, entry.user, entry.name, entry.reason, entry.text, entry.at.Unix())
}

// removals counts what was removed from user since then.
func (s store) removals(ctx context.Context, community, user messaging.Address, since time.Time) (int, error) {
	var count int

	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM spam_removed WHERE community = ? AND user = ? AND at > ?`,
		community, user, since.Unix()).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count removals: %w", err)
	}

	return count, nil
}

func (s store) latest(ctx context.Context, limit int) (found []removal, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, reason, text, at FROM spam_removed ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("read removals: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var (
			entry removal
			unix  int64
		)

		err = rows.Scan(&entry.id, &entry.name, &entry.reason, &entry.text, &unix)
		if err != nil {
			return nil, fmt.Errorf("read a removal: %w", err)
		}

		entry.at = time.Unix(unix, 0)
		found = append(found, entry)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read rows: %w", err)
	}

	return found, nil
}

func (s store) addSample(ctx context.Context, community messaging.Address, text string) error {
	return s.write(ctx, `INSERT OR IGNORE INTO spam_samples (community, text) VALUES (?, ?)`, community, text)
}

func (s store) isSample(ctx context.Context, community messaging.Address, text string) (bool, error) {
	return s.has(ctx, `SELECT COUNT(*) FROM spam_samples WHERE community = ? AND text = ?`, community, text)
}

// allow forgets the sample that matches the removal in row.
func (s store) allow(ctx context.Context, row string) error {
	var community, text string

	err := s.db.QueryRowContext(ctx, `SELECT community, text FROM spam_removed WHERE id = ?`, row).
		Scan(&community, &text)
	if err != nil {
		return fmt.Errorf("find the removal: %w", err)
	}

	return s.write(ctx, `DELETE FROM spam_samples WHERE community = ? AND text = ?`, community, normalize(text))
}

func (s store) addWord(ctx context.Context, community messaging.Address, word string) error {
	return s.write(ctx, `INSERT OR IGNORE INTO spam_words (community, word) VALUES (?, ?)`, community, word)
}

func (s store) removeWord(ctx context.Context, community messaging.Address, word string) (bool, error) {
	return module.Change(ctx, s.db, `DELETE FROM spam_words WHERE community = ? AND word = ?`, community, word)
}

func (s store) words(ctx context.Context, community messaging.Address) (found []string, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT word FROM spam_words WHERE community = ? ORDER BY word`, community)
	if err != nil {
		return nil, fmt.Errorf("read blocked words: %w", err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var word string

		err = rows.Scan(&word)
		if err != nil {
			return nil, fmt.Errorf("read a blocked word: %w", err)
		}

		found = append(found, word)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read rows: %w", err)
	}

	return found, nil
}

// move takes along what a community that joined another kept.
func (s store) move(ctx context.Context, change *sql.Tx, moved module.Move) error {
	if moved.From != moved.Chat {
		return nil
	}

	for _, query := range []string{
		`UPDATE OR IGNORE spam_newcomers SET community = :target WHERE community = :source`,
		`UPDATE spam_removed SET community = :target WHERE community = :source`,
		`UPDATE OR IGNORE spam_samples SET community = :target WHERE community = :source`,
		`UPDATE OR IGNORE spam_words SET community = :target WHERE community = :source`,
	} {
		_, err := change.ExecContext(ctx, query, moved.Args()...)
		if err != nil {
			return fmt.Errorf("move spam records: %w", err)
		}
	}

	return nil
}

// forget drops what is kept about a community that no longer exists.
func (s store) forget(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	for _, query := range []string{
		`DELETE FROM spam_newcomers WHERE community = ?`,
		`DELETE FROM spam_removed WHERE community = ?`,
		`DELETE FROM spam_samples WHERE community = ?`,
		`DELETE FROM spam_words WHERE community = ?`,
	} {
		_, err := change.ExecContext(ctx, query, place)
		if err != nil {
			return fmt.Errorf("forget spam records: %w", err)
		}
	}

	return nil
}
