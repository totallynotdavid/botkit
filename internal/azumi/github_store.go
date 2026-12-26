package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

// errDayIsFull is what reserve fails with over the limit.
var errDayIsFull = errors.New("the changes of the day are used up")

// githubStore is the only one that reads and writes the tables of GitHub.
type githubStore struct{ tables *tables.Store }

// connection is the account as it is kept.
type connection struct {
	permissions

	// sealed is the token, which only the vault can open.
	sealed, hint, login, scopes string
	since                       time.Time
}

// connection fails with errNoAccount when there is none.
func (s githubStore) connection(ctx context.Context) (connection, error) {
	row, err := s.tables.GithubAccount(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return connection{}, errNoAccount
	}

	if err != nil {
		return connection{}, fmt.Errorf("read the GitHub account: %w", err)
	}

	return connection{
		permissions: permissions{
			Open: row.MayOpen, Comment: row.MayComment, Create: row.MayCreate, Commit: row.MayCommit,
			Publish: row.MayPublish, Public: row.MayBePublic, PerDay: row.PerDay, Owner: row.Owner, OnlyChosen: row.OnlyChosen,
		},
		sealed: row.Token, hint: row.Hint, login: row.Login, scopes: row.Scopes, since: time.Unix(row.Since, 0),
	}, nil
}

// connect replaces the account. What the bot may do stays, and a first account gets
// only the changes a day.
func (s githubStore) connect(ctx context.Context, made connection) error {
	err := s.tables.ConnectGithub(ctx, tables.ConnectGithubParams{
		Token: made.sealed, Hint: made.hint, Login: made.login, Scopes: made.scopes, Since: made.since.Unix(),
		PerDay: made.PerDay,
	})
	if err != nil {
		return fmt.Errorf("keep the GitHub account: %w", err)
	}

	return nil
}

// disconnect also forgets what the bot was allowed to do.
func (s githubStore) disconnect(ctx context.Context) error {
	err := s.tables.DisconnectGithub(ctx)
	if err != nil {
		return fmt.Errorf("disconnect GitHub: %w", err)
	}

	return nil
}

func (s githubStore) permit(ctx context.Context, allowed permissions) error {
	err := s.tables.PermitGithub(ctx, tables.PermitGithubParams{
		Owner: allowed.Owner, OnlyChosen: allowed.OnlyChosen, MayOpen: allowed.Open, MayComment: allowed.Comment,
		MayCreate: allowed.Create, MayCommit: allowed.Commit, MayPublish: allowed.Publish, MayBePublic: allowed.Public,
		PerDay: allowed.PerDay,
	})
	if err != nil {
		return fmt.Errorf("change what the bot may do on GitHub: %w", err)
	}

	return nil
}

// serves reports whether the bot uses GitHub in chat.
func (s githubStore) serves(ctx context.Context, chat messaging.Address) (bool, error) {
	isServed, err := s.tables.GithubServes(ctx, chat)
	if err != nil {
		return false, fmt.Errorf("look up where GitHub is used: %w", err)
	}

	return isServed, nil
}

func (s githubStore) chats(ctx context.Context) ([]messaging.Address, error) {
	chats, err := s.tables.GithubChats(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the chats that use GitHub: %w", err)
	}

	return chats, nil
}

func (s githubStore) addChat(ctx context.Context, chat messaging.Address) error {
	err := s.tables.AddGithubChat(ctx, chat)
	if err != nil {
		return fmt.Errorf("use GitHub in a chat: %w", err)
	}

	return nil
}

func (s githubStore) removeChat(ctx context.Context, chat string) error {
	err := s.tables.RemoveGithubChat(ctx, messaging.Address(chat))
	if err != nil {
		return fmt.Errorf("stop using GitHub in a chat: %w", err)
	}

	return nil
}

// repository is one that the bot may change.
type repository struct {
	name  string
	since time.Time
}

func (s githubStore) repositories(ctx context.Context) ([]repository, error) {
	rows, err := s.tables.GithubRepositories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the GitHub repositories: %w", err)
	}

	return each(rows, func(row *tables.GithubRepository) repository {
		return repository{name: row.Name, since: time.Unix(row.Since, 0)}
	}), nil
}

func (s githubStore) isListed(ctx context.Context, name string) (bool, error) {
	isThere, err := s.tables.IsGithubRepository(ctx, name)
	if err != nil {
		return false, fmt.Errorf("look up a GitHub repository: %w", err)
	}

	return isThere, nil
}

func (s githubStore) addRepository(ctx context.Context, name string, now time.Time) error {
	err := s.tables.AddGithubRepository(ctx, tables.AddGithubRepositoryParams{Name: name, Since: now.Unix()})
	if err != nil {
		return fmt.Errorf("let the bot change a GitHub repository: %w", err)
	}

	return nil
}

func (s githubStore) removeRepository(ctx context.Context, name string) error {
	err := s.tables.RemoveGithubRepository(ctx, name)
	if err != nil {
		return fmt.Errorf("keep the bot from a GitHub repository: %w", err)
	}

	return nil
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
	entry, err := s.tables.ReserveGithubChange(ctx, tables.ReserveGithubChangeParams{
		At: wanted.at.Unix(), Chat: wanted.chat, Who: wanted.who, Action: wanted.action, Repo: wanted.repo,
		Since: wanted.at.Add(-changesWindow).Unix(), Most: int64(perDay),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errDayIsFull
	}

	if err != nil {
		return 0, fmt.Errorf("log a change on GitHub: %w", err)
	}

	return entry, nil
}

func (s githubStore) finish(ctx context.Context, entry int64, repo, detail string) error {
	err := s.tables.FinishGithubChange(ctx, tables.FinishGithubChangeParams{Repo: repo, Detail: detail, ID: entry})
	if err != nil {
		return fmt.Errorf("log a change on GitHub: %w", err)
	}

	return nil
}

// giveBack takes a change that failed out of the log. It does so too when the time
// for the answer is over.
func (s githubStore) giveBack(ctx context.Context, entry int64) error {
	err := s.tables.RemoveGithubChange(context.WithoutCancel(ctx), entry)
	if err != nil {
		return fmt.Errorf("log that a change on GitHub failed: %w", err)
	}

	return nil
}

func (s githubStore) lastChanges(ctx context.Context, most int) ([]logged, error) {
	rows, err := s.tables.LastGithubChanges(ctx, int64(most))
	if err != nil {
		return nil, fmt.Errorf("list the changes on GitHub: %w", err)
	}

	return each(rows, func(row *tables.GithubChange) logged {
		return logged{
			id: row.ID, at: time.Unix(row.At, 0), chat: row.Chat, who: row.Who, action: row.Action, repo: row.Repo,
			detail: row.Detail,
		}
	}), nil
}

func (s githubStore) changesSince(ctx context.Context, start time.Time) (int, error) {
	count, err := s.tables.CountGithubChanges(ctx, start.Unix())
	if err != nil {
		return 0, fmt.Errorf("count the changes on GitHub: %w", err)
	}

	return int(count), nil
}

// forgetGithubChat keeps the changes in the log, because they count for the day.
func forgetGithubChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	queries := tables.New(change)

	err := errors.Join(queries.RemoveGithubChat(ctx, place), queries.ForgetGithubChanges(ctx, place))
	if err != nil {
		return fmt.Errorf("forget the GitHub of a chat: %w", err)
	}

	return nil
}
