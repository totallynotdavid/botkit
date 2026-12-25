package azumi

import (
	"cmp"
	"context"
	"errors"
	"strings"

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

	entry, err := h.store.reserve(ctx, logged{
		at: req.Message.Time, chat: req.Message.Chat, who: req.Message.PushName, action: wanted.action, repo: wanted.repo,
	}, own.PerDay)
	if errors.Is(err, errDayIsFull) {
		return messaging.Refuse("The bot may make %s a day on GitHub, and they are used up.", counted(own.PerDay, "change"))
	}

	if err != nil {
		return err
	}

	done, err := run(own)
	if err != nil {
		return errors.Join(err, h.store.giveBack(ctx, entry))
	}

	return h.store.finish(ctx, entry, cmp.Or(done.repo, wanted.repo), cut(done.detail, maxDetail))
}

func (h hub) check(ctx context.Context, own *account, wanted change) error {
	if !own.allows(wanted.action) {
		return messaging.Refuse("The operator does not let the bot %s. It is a setting on the website of the bot.", wanted.action)
	}

	if wanted.repo == "" {
		return nil
	}

	isListed, err := h.store.isListed(ctx, wanted.repo)
	if err != nil {
		return err
	}

	if !isListed {
		return messaging.Refuse("%s is not one of the repositories that the operator lets the bot change.", wanted.repo)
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
