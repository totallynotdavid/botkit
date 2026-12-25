package azumi

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/github"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// The changes that the bot can make on GitHub, as the log and the refusals name them.
const (
	openIssue        = "open an issue"
	comment          = "comment"
	createRepository = "create a repository"
	changeVisibility = "change who sees a repository"
	commitFiles      = "commit files"
	publishSite      = "publish a website"
)

const maxDetail = 500

// change is one that somebody asks for.
type change struct {
	action string
	// repo is empty for one that does not exist yet.
	repo string
}

// made is what came of a change.
type made struct {
	// repo is the one that was changed.
	repo string
	// detail is what the log keeps of it, such as a link.
	detail string
}

// change makes a change that the operator allows, and logs it. It refuses in the
// order in which the operator would have to set things right.
func (h hub) change(
	ctx context.Context, req module.Request, wanted change, run func(own *account) (made, error),
) error {
	own, err := h.load(ctx)
	if err != nil {
		return err
	}

	err = h.check(ctx, own, wanted)
	if err != nil {
		return err
	}

	entry, err := h.reserve(ctx, req, own, wanted)
	if err != nil {
		return err
	}

	done, err := run(own)
	if err != nil {
		return errors.Join(err, h.giveBack(ctx, entry))
	}

	_, err = h.database.ExecContext(ctx, `UPDATE azumi_github_log SET repo = ?, detail = ? WHERE id = ?`,
		cmp.Or(done.repo, wanted.repo), cut(done.detail, maxDetail), entry)
	if err != nil {
		return fmt.Errorf("log a change on GitHub: %w", err)
	}

	return nil
}

func (h hub) check(ctx context.Context, own *account, wanted change) error {
	if !own.allows(wanted.action) {
		return messaging.Refuse("The operator does not let the bot %s. It is a setting on the website of the bot.", wanted.action)
	}

	if wanted.repo == "" {
		return nil
	}

	isListed, err := h.isListed(ctx, wanted.repo)
	if err != nil {
		return err
	}

	if !isListed {
		return messaging.Refuse("%s is not one of the repositories that the operator lets the bot change.", wanted.repo)
	}

	return nil
}

// reserve logs the change before it is made, so that changes at the same time cannot
// pass the limit of the day together.
func (h hub) reserve(ctx context.Context, req module.Request, own *account, wanted change) (int64, error) {
	var entry int64

	err := h.database.QueryRowContext(ctx, `
INSERT INTO azumi_github_log (at, chat, who, action, repo, detail)
SELECT ?, ?, ?, ?, ?, 'not finished' WHERE (SELECT count(*) FROM azumi_github_log WHERE at > ?) < ?
RETURNING id`,
		req.Message.Time.Unix(), req.Message.Chat, req.Message.PushName, wanted.action, wanted.repo,
		req.Message.Time.Add(-changesWindow).Unix(), own.PerDay).Scan(&entry)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, messaging.Refuse("The bot may make %s a day on GitHub, and they are used up.", counted(own.PerDay, "change"))
	}

	if err != nil {
		return 0, fmt.Errorf("log a change on GitHub: %w", err)
	}

	return entry, nil
}

// giveBack takes a change that failed out of the log. It does so too when the time
// for the answer is over.
func (h hub) giveBack(ctx context.Context, entry int64) error {
	_, err := h.database.ExecContext(context.WithoutCancel(ctx), `DELETE FROM azumi_github_log WHERE id = ?`, entry)
	if err != nil {
		return fmt.Errorf("log that a change on GitHub failed: %w", err)
	}

	return nil
}

func cut(text string, limit int) string {
	runes := []rune(text)

	return string(runes[:min(len(runes), limit)])
}

// asker says who asked for a change and where. It goes on GitHub, where an @ would
// call an account that has nothing to do with it.
func asker(ctx context.Context, req module.Request) string {
	who := "someone"
	if name := plain(req.Message.PushName); name != "" {
		who = name
	}

	if !req.Message.Group {
		return "Asked for by " + who + "."
	}

	community, err := req.Chat.Community()
	if err != nil {
		return "Asked for by " + who + "."
	}

	place, err := community.CommunityName(ctx, req.Message.Community)
	if err != nil || plain(place) == "" {
		return "Asked for by " + who + "."
	}

	return "Asked for by " + who + " in " + plain(place) + "."
}

// plain is a name without what Markdown or GitHub would make something of.
func plain(name string) string {
	kept := strings.Map(func(letter rune) rune {
		if strings.ContainsRune("@#<>[]()*_`~|\\", letter) {
			return -1
		}

		return letter
	}, name)

	return strings.Join(strings.Fields(kept), " ")
}

// logged is a change in the log.
type logged struct {
	id                        int64
	at                        time.Time
	chat                      messaging.Address
	who, action, repo, detail string
}

func (h hub) lastChanges(ctx context.Context, most int) ([]logged, error) {
	found, err := module.Read(ctx, h.database, func(rows *sql.Rows) (logged, error) {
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

func (h hub) changesSince(ctx context.Context, start time.Time) (int, error) {
	var count int

	err := h.database.QueryRowContext(ctx, `SELECT count(*) FROM azumi_github_log WHERE at > ?`, start.Unix()).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count the changes on GitHub: %w", err)
	}

	return count, nil
}

// verdict says whether the bot can really change a repository that the operator
// lets it change. The found is nil when GitHub does not show it.
func (a *account) verdict(found *github.Repository, isGranted bool) string {
	switch {
	case found == nil:
		return "The account cannot see it"
	case found.IsArchived:
		return "It is archived, so nobody can change it"
	case a.isApp:
		return verdictOfApp(found, isGranted)
	default:
		return a.verdictOfToken(found, isGranted)
	}
}

func (a *account) verdictOfToken(found *github.Repository, isGranted bool) string {
	switch {
	case !a.isClassic() && !isGranted:
		return "The token was not given this repository"
	case !a.reaches(found):
		return "The token lacks the scope for it"
	case !found.Permissions.Push:
		return "Issues and comments only. The account may not push"
	case !found.HasIssues:
		return "Files only. Its issues are switched off"
	case !a.isClassic():
		return "Ready, for what the token allows"
	default:
		return "Ready"
	}
}

// verdictOfApp leaves out whether the account may push. GitHub says of every
// repository that an App may not, even when it may.
func verdictOfApp(found *github.Repository, isGranted bool) string {
	switch {
	case !isGranted:
		return "The GitHub App is not installed on it"
	case !found.HasIssues:
		return "Files only. Its issues are switched off"
	default:
		return "Ready, for what the GitHub App may do"
	}
}

// reaches says whether the scopes of the token cover a repository. A fine-grained
// token has none to go by.
func (a *account) reaches(found *github.Repository) bool {
	if !a.isClassic() {
		return true
	}

	for scope := range strings.SplitSeq(a.scopes, ", ") {
		if scope == "repo" || scope == "public_repo" && !found.IsPrivate {
			return true
		}
	}

	return false
}
