package yunta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/github"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// changesPerDay is how many changes a new account may make in a day.
	changesPerDay    = 10
	maxChangesPerDay = 100
	changesWindow    = 24 * time.Hour

	// shownOfToken is how many letters of a token tell the operator which one it is.
	shownOfToken = 4
)

// There is one account. The log has every change that the bot made or is making, and
// times are Unix seconds.
const githubSchema = `
CREATE TABLE IF NOT EXISTS yunta_github (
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
CREATE TABLE IF NOT EXISTS yunta_github_chats (chat TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS yunta_github_repos (
    name TEXT PRIMARY KEY COLLATE NOCASE,
    since INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS yunta_github_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    at INTEGER NOT NULL,
    chat TEXT NOT NULL,
    who TEXT NOT NULL,
    action TEXT NOT NULL,
    repo TEXT NOT NULL,
    detail TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS yunta_github_log_at ON yunta_github_log (at);
`

var errNoAccount = messaging.Refuse("No GitHub account is connected. The operator connects one on the website of the bot.")

// permissions are what the operator lets the bot do on GitHub. Its fields are those
// of the form.
type permissions struct {
	Open       bool   `label:"Open issues"`
	Comment    bool   `label:"Comment on issues and pull requests"`
	Create     bool   `label:"Create repositories, and choose who sees them"`
	Commit     bool   `label:"Commit files"`
	Publish    bool   `about:"Works for public repositories, unless the account pays for more."          label:"Publish websites"`
	Public     bool   `about:"Without this, every new repository is private."                            label:"Let repositories be public"`
	PerDay     int    `about:"In all chats together. With 0 the bot changes nothing."                    label:"Changes a day"`
	Owner      string `about:"An organization of the account. Empty is the account itself."              label:"New repositories belong to"      optional:"true"`
	OnlyChosen bool   `about:"The chats are in a list below. In any other, the bot does not mention it." label:"Use GitHub in chosen chats only"`
}

// allows reports whether the operator switched action on.
func (p permissions) allows(action string) bool {
	switch action {
	case openIssue:
		return p.Open
	case comment:
		return p.Comment
	case createRepository, changeVisibility:
		return p.Create
	case commitFiles:
		return p.Commit
	case publishSite:
		return p.Publish
	default:
		return false
	}
}

type account struct {
	permissions

	login, scopes, hint string
	since               time.Time
	client              github.Client
}

// isClassic reports whether GitHub says what the token may do.
func (a *account) isClassic() bool { return a.scopes != "" }

// hub is the GitHub account of the bot.
type hub struct {
	database *sql.DB
	vault    *module.Vault
	address  string
	shelf    shelf
	log      *slog.Logger
}

// load reads the account. It fails with errNoAccount when there is none.
func (h hub) load(ctx context.Context) (*account, error) {
	var (
		own    account
		sealed string
		since  int64
	)

	err := h.database.QueryRowContext(ctx, `
SELECT token, hint, login, scopes, since, owner, only_chosen,
       may_open, may_comment, may_create, may_commit, may_publish, may_be_public, per_day FROM yunta_github`).
		Scan(&sealed, &own.hint, &own.login, &own.scopes, &since, &own.Owner, &own.OnlyChosen,
			&own.Open, &own.Comment, &own.Create, &own.Commit, &own.Publish, &own.Public, &own.PerDay)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoAccount
	}

	if err != nil {
		return nil, fmt.Errorf("read the GitHub account: %w", err)
	}

	token, err := h.vault.Open(githubFeature, sealed)
	if errors.Is(err, module.ErrSealed) {
		return nil, messaging.Refuse("The password of the website is another one now, so the operator has to connect GitHub again.")
	}

	if err != nil {
		return nil, fmt.Errorf("open the GitHub token: %w", err)
	}

	own.since, own.client = time.Unix(since, 0), github.New(h.address, token)

	return &own, nil
}

type connecting struct {
	Token module.Secret `about:"Make one on github.com under Settings, Developer settings. The bot can do at most what it allows." label:"Token"`
}

// connect keeps the token once GitHub accepts it. What the bot may do stays.
func (h hub) connect(ctx context.Context, visit module.Visit, _ string, asked connecting) (string, error) {
	token := strings.TrimSpace(string(asked.Token))

	own, err := github.New(h.address, token).Account(ctx)
	if err != nil {
		return "", err
	}

	sealed, err := h.vault.Seal(githubFeature, token)
	if err != nil {
		return "", fmt.Errorf("seal the GitHub token: %w", err)
	}

	hint := token[max(0, len(token)-shownOfToken):]

	_, err = h.database.ExecContext(ctx, `
INSERT INTO yunta_github (id, token, hint, login, scopes, since, per_day) VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET token = excluded.token, hint = excluded.hint, login = excluded.login,
    scopes = excluded.scopes, since = excluded.since`,
		sealed, hint, own.Login, strings.Join(own.Scopes, ", "), visit.Now.Unix(), changesPerDay)
	if err != nil {
		return "", fmt.Errorf("keep the GitHub account: %w", err)
	}

	return "Connected as " + own.Login + ".", nil
}

// disconnect also forgets what the bot was allowed to do.
func (h hub) disconnect(ctx context.Context) error {
	_, err := h.database.ExecContext(ctx, `DELETE FROM yunta_github`)
	if err != nil {
		return fmt.Errorf("disconnect GitHub: %w", err)
	}

	return nil
}

func (h hub) permit(ctx context.Context, _ module.Visit, _ string, asked permissions) (string, error) {
	own, err := h.load(ctx)
	if err != nil {
		return "", err
	}

	if asked.PerDay < 0 || asked.PerDay > maxChangesPerDay {
		return "", messaging.Refuse("The changes a day go from 0 to %d.", maxChangesPerDay)
	}

	asked.Owner, err = own.ownerCalled(ctx, asked.Owner)
	if err != nil {
		return "", err
	}

	_, err = h.database.ExecContext(ctx, `
UPDATE yunta_github SET owner = ?, only_chosen = ?, may_open = ?, may_comment = ?, may_create = ?, may_commit = ?,
    may_publish = ?, may_be_public = ?, per_day = ?`,
		asked.Owner, asked.OnlyChosen, asked.Open, asked.Comment, asked.Create, asked.Commit,
		asked.Publish, asked.Public, asked.PerDay)
	if err != nil {
		return "", fmt.Errorf("change what the bot may do on GitHub: %w", err)
	}

	return saidSaved, nil
}

// ownerCalled returns the organization called name, or empty for the account itself.
func (a *account) ownerCalled(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, a.login) {
		return "", nil
	}

	names, err := a.client.Organizations(ctx)
	if err != nil {
		return "", err
	}

	index := slices.IndexFunc(names, func(one string) bool { return strings.EqualFold(one, name) })
	if index < 0 {
		return "", messaging.Refuse("%s is not an organization that the token shows. It shows: %s.",
			name, strings.Join(append([]string{a.login}, names...), ", "))
	}

	return names[index], nil
}

// serves reports whether the bot uses GitHub in chat.
func (h hub) serves(ctx context.Context, chat messaging.Address) (bool, error) {
	var isServed bool

	err := h.database.QueryRowContext(ctx, `
SELECT NOT EXISTS (SELECT 1 FROM yunta_github WHERE only_chosen)
    OR EXISTS (SELECT 1 FROM yunta_github_chats WHERE chat = ?)`, chat).Scan(&isServed)
	if err != nil {
		return false, fmt.Errorf("look up where GitHub is used: %w", err)
	}

	return isServed, nil
}

// forgetGithubChat keeps the changes in the log, because they count for the day.
func forgetGithubChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	for _, query := range []string{
		`DELETE FROM yunta_github_chats WHERE chat = ?`,
		`UPDATE yunta_github_log SET chat = '', who = '' WHERE chat = ?`,
	} {
		_, err := change.ExecContext(ctx, query, place)
		if err != nil {
			return fmt.Errorf("forget the GitHub of a chat: %w", err)
		}
	}

	return nil
}

// repository is one that the bot may change.
type repository struct {
	name  string
	since time.Time
}

func (h hub) repositories(ctx context.Context) ([]repository, error) {
	found, err := module.Read(ctx, h.database, func(rows *sql.Rows) (repository, error) {
		var (
			one   repository
			since int64
		)

		err := rows.Scan(&one.name, &since)
		one.since = time.Unix(since, 0)

		return one, err
	}, `SELECT name, since FROM yunta_github_repos ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list the GitHub repositories: %w", err)
	}

	return found, nil
}

func (h hub) isListed(ctx context.Context, name string) (bool, error) {
	var isListed bool

	err := h.database.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM yunta_github_repos WHERE name = ?)`, name).Scan(&isListed)
	if err != nil {
		return false, fmt.Errorf("look up a GitHub repository: %w", err)
	}

	return isListed, nil
}

func (h hub) enlist(ctx context.Context, name string, now time.Time) error {
	_, err := h.database.ExecContext(ctx,
		`INSERT OR IGNORE INTO yunta_github_repos (name, since) VALUES (?, ?)`, name, now.Unix())
	if err != nil {
		return fmt.Errorf("let the bot change a GitHub repository: %w", err)
	}

	return nil
}
