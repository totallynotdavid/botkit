package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// There is one account. Its token is empty for the GitHub App of the settings. The log
// has every change that the bot made or is making, and times are Unix seconds.
const githubSchema = `
CREATE TABLE IF NOT EXISTS azumi_github (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    token TEXT NOT NULL,
    hint TEXT NOT NULL,
    login TEXT NOT NULL,
    scopes TEXT NOT NULL,
    since INTEGER NOT NULL,
    owner TEXT NOT NULL DEFAULT '',
    only_chosen INTEGER NOT NULL DEFAULT 0,
    may_open INTEGER NOT NULL DEFAULT 0,
    may_comment INTEGER NOT NULL DEFAULT 0,
    may_create INTEGER NOT NULL DEFAULT 0,
    may_commit INTEGER NOT NULL DEFAULT 0,
    may_publish INTEGER NOT NULL DEFAULT 0,
    may_be_public INTEGER NOT NULL DEFAULT 0,
    per_day INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_github_chats (chat TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS azumi_github_repos (
    name TEXT PRIMARY KEY COLLATE NOCASE,
    since INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS azumi_github_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    at INTEGER NOT NULL,
    chat TEXT NOT NULL,
    who TEXT NOT NULL,
    action TEXT NOT NULL,
    repo TEXT NOT NULL,
    detail TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_github_log_at ON azumi_github_log (at);
`

// errDayIsFull is what reserve fails with over the limit.
var errDayIsFull = errors.New("the changes of the day are used up")

// githubStore is the only one that reads and writes the tables of GitHub.
type githubStore struct{ database *sql.DB }

// connection is the account as it is kept.
type connection struct {
	permissions

	// sealed is the token, which only the vault can open.
	sealed, hint, login, scopes string
	since                       time.Time
}

// connection fails with errNoAccount when there is none.
func (s githubStore) connection(ctx context.Context) (connection, error) {
	var (
		kept  connection
		since int64
	)

	err := s.database.QueryRowContext(ctx, `
SELECT token, hint, login, scopes, since, owner, only_chosen,
       may_open, may_comment, may_create, may_commit, may_publish, may_be_public, per_day FROM azumi_github`).
		Scan(&kept.sealed, &kept.hint, &kept.login, &kept.scopes, &since, &kept.Owner, &kept.OnlyChosen,
			&kept.Open, &kept.Comment, &kept.Create, &kept.Commit, &kept.Publish, &kept.Public, &kept.PerDay)
	if errors.Is(err, sql.ErrNoRows) {
		return connection{}, errNoAccount
	}

	if err != nil {
		return connection{}, fmt.Errorf("read the GitHub account: %w", err)
	}

	kept.since = time.Unix(since, 0)

	return kept, nil
}

// connect replaces the account. What the bot may do stays, and a first account gets
// only the changes a day.
func (s githubStore) connect(ctx context.Context, made connection) error {
	return s.write(ctx, "keep the GitHub account", `
INSERT INTO azumi_github (id, token, hint, login, scopes, since, per_day) VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET token = excluded.token, hint = excluded.hint, login = excluded.login,
    scopes = excluded.scopes, since = excluded.since`,
		made.sealed, made.hint, made.login, made.scopes, made.since.Unix(), made.PerDay)
}

// disconnect also forgets what the bot was allowed to do.
func (s githubStore) disconnect(ctx context.Context) error {
	return s.write(ctx, "disconnect GitHub", `DELETE FROM azumi_github`)
}

func (s githubStore) permit(ctx context.Context, allowed permissions) error {
	return s.write(ctx, "change what the bot may do on GitHub", `
UPDATE azumi_github SET owner = ?, only_chosen = ?, may_open = ?, may_comment = ?, may_create = ?, may_commit = ?,
    may_publish = ?, may_be_public = ?, per_day = ?`,
		allowed.Owner, allowed.OnlyChosen, allowed.Open, allowed.Comment, allowed.Create, allowed.Commit,
		allowed.Publish, allowed.Public, allowed.PerDay)
}

// serves reports whether the bot uses GitHub in chat.
func (s githubStore) serves(ctx context.Context, chat messaging.Address) (bool, error) {
	return s.holds(ctx, "look up where GitHub is used", `
SELECT NOT EXISTS (SELECT 1 FROM azumi_github WHERE only_chosen)
    OR EXISTS (SELECT 1 FROM azumi_github_chats WHERE chat = ?)`, chat)
}

func (s githubStore) chats(ctx context.Context) ([]messaging.Address, error) {
	chats, err := module.Read(ctx, s.database, func(rows *sql.Rows) (messaging.Address, error) {
		var chat messaging.Address

		err := rows.Scan(&chat)

		return chat, err
	}, `SELECT chat FROM azumi_github_chats ORDER BY chat`)
	if err != nil {
		return nil, fmt.Errorf("list the chats that use GitHub: %w", err)
	}

	return chats, nil
}

func (s githubStore) addChat(ctx context.Context, chat messaging.Address) error {
	return s.write(ctx, "use GitHub in a chat", `INSERT OR IGNORE INTO azumi_github_chats (chat) VALUES (?)`, chat)
}

func (s githubStore) removeChat(ctx context.Context, chat string) error {
	return s.write(ctx, "stop using GitHub in a chat", `DELETE FROM azumi_github_chats WHERE chat = ?`, chat)
}

// repository is one that the bot may change.
type repository struct {
	name  string
	since time.Time
}

func (s githubStore) repositories(ctx context.Context) ([]repository, error) {
	found, err := module.Read(ctx, s.database, func(rows *sql.Rows) (repository, error) {
		var (
			one   repository
			since int64
		)

		err := rows.Scan(&one.name, &since)
		one.since = time.Unix(since, 0)

		return one, err
	}, `SELECT name, since FROM azumi_github_repos ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list the GitHub repositories: %w", err)
	}

	return found, nil
}

func (s githubStore) isListed(ctx context.Context, name string) (bool, error) {
	return s.holds(ctx, "look up a GitHub repository", `SELECT EXISTS (SELECT 1 FROM azumi_github_repos WHERE name = ?)`, name)
}

func (s githubStore) addRepository(ctx context.Context, name string, now time.Time) error {
	return s.write(ctx, "let the bot change a GitHub repository",
		`INSERT OR IGNORE INTO azumi_github_repos (name, since) VALUES (?, ?)`, name, now.Unix())
}

func (s githubStore) removeRepository(ctx context.Context, name string) error {
	return s.write(ctx, "keep the bot from a GitHub repository", `DELETE FROM azumi_github_repos WHERE name = ?`, name)
}

// logged is a change in the log.
type logged struct {
	id                        int64
	at                        time.Time
	chat                      messaging.Address
	who, action, repo, detail string
}

// reserve logs a change before it is made, so that changes at the same time cannot
// pass the limit of the day together. It fails with errDayIsFull over perDay.
func (s githubStore) reserve(ctx context.Context, wanted logged, perDay int) (int64, error) {
	var entry int64

	err := s.database.QueryRowContext(ctx, `
INSERT INTO azumi_github_log (at, chat, who, action, repo, detail)
SELECT ?, ?, ?, ?, ?, 'not finished' WHERE (SELECT count(*) FROM azumi_github_log WHERE at > ?) < ?
RETURNING id`,
		wanted.at.Unix(), wanted.chat, wanted.who, wanted.action, wanted.repo,
		wanted.at.Add(-changesWindow).Unix(), perDay).Scan(&entry)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errDayIsFull
	}

	if err != nil {
		return 0, fmt.Errorf("log a change on GitHub: %w", err)
	}

	return entry, nil
}

func (s githubStore) finish(ctx context.Context, entry int64, repo, detail string) error {
	return s.write(ctx, "log a change on GitHub", `UPDATE azumi_github_log SET repo = ?, detail = ? WHERE id = ?`, repo, detail, entry)
}

// giveBack takes a change that failed out of the log. It does so too when the time
// for the answer is over.
func (s githubStore) giveBack(ctx context.Context, entry int64) error {
	return s.write(context.WithoutCancel(ctx), "log that a change on GitHub failed",
		`DELETE FROM azumi_github_log WHERE id = ?`, entry)
}

func (s githubStore) lastChanges(ctx context.Context, most int) ([]logged, error) {
	found, err := module.Read(ctx, s.database, func(rows *sql.Rows) (logged, error) {
		var (
			one logged
			at  int64
		)

		err := rows.Scan(&one.id, &at, &one.chat, &one.who, &one.action, &one.repo, &one.detail)
		one.at = time.Unix(at, 0)

		return one, err
	}, `SELECT id, at, chat, who, action, repo, detail FROM azumi_github_log ORDER BY id DESC LIMIT ?`, most)
	if err != nil {
		return nil, fmt.Errorf("list the changes on GitHub: %w", err)
	}

	return found, nil
}

func (s githubStore) changesSince(ctx context.Context, start time.Time) (int, error) {
	var count int

	err := s.database.QueryRowContext(ctx, `SELECT count(*) FROM azumi_github_log WHERE at > ?`, start.Unix()).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count the changes on GitHub: %w", err)
	}

	return count, nil
}

// write runs one statement. The task says what fails when it does.
func (s githubStore) write(ctx context.Context, task, query string, args ...any) error {
	_, err := s.database.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%s: %w", task, err)
	}

	return nil
}

// holds asks a yes or no question.
func (s githubStore) holds(ctx context.Context, task, query string, args ...any) (bool, error) {
	var isSo bool

	err := s.database.QueryRowContext(ctx, query, args...).Scan(&isSo)
	if err != nil {
		return false, fmt.Errorf("%s: %w", task, err)
	}

	return isSo, nil
}

// forgetGithubChat keeps the changes in the log, because they count for the day.
func forgetGithubChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	for _, query := range []string{
		`DELETE FROM azumi_github_chats WHERE chat = ?`,
		`UPDATE azumi_github_log SET chat = '', who = '' WHERE chat = ?`,
	} {
		_, err := change.ExecContext(ctx, query, place)
		if err != nil {
			return fmt.Errorf("forget the GitHub of a chat: %w", err)
		}
	}

	return nil
}
