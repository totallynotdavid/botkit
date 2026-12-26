package azumi

import (
	"context"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	roadmapFeature = "roadmap"

	// maxVotes is how many open items one supporter can back at a time.
	maxVotes = 3
	// toldShipped is how many finished items the bot tells of.
	toldShipped = 5
)

// The states of an item.
const (
	proposed = "proposed"
	open     = "open"
	shipped  = "shipped"
	declined = "declined"
)

const roadmapGuide = `The roadmap, which is what gets built next:
- Anyone can ask for it. Only people who chipped in vote and suggest. A vote weighs more the more they gave, up to a limit, and each of them backs up to 3 open items at a time.
- Keep the number of each item when you read the list out, because people vote by it.
- Votes put the items in order. They never switch a feature on: your operator does that.
- When someone cannot vote, say why once. Mention that they can chip in, and do not press.`

// roadmap is what the supporters want next.
type roadmap struct {
	store      roadmapStore
	supporters supportersStore
}

// backing says who is behind the item.
func (w *wish) backing() string {
	if w.backers == 0 {
		return "no backers yet"
	}

	return counted(w.points, "point") + " from " + counted(w.backers, "supporter")
}

func (r roadmap) module() module.Module {
	type voted struct {
		Number int64 `about:"The number of the item in the list"`
	}

	type suggested struct {
		Title  string `about:"What they want, in one line and in their words"`
		Detail string `about:"What else they said about it"                   optional:"true"`
	}

	return module.Module{
		Name: roadmapFeature, About: "Shows what gets built next, and lets the supporters vote on it and suggest more.",
		Guide: roadmapGuide, Page: r.page(),
		Tools: []module.Tool{{
			Name:        "list_roadmap",
			Description: "Look up what may be built next, the most wanted first, and what was finished last.",
			Place:       module.InBoth, Unasked: true,
			Run: module.Takes(func(ctx context.Context, _ module.Request, _ struct{}) (string, error) {
				return r.told(ctx)
			}),
		}, {
			Name:        "vote_roadmap",
			Description: "Back an item of the roadmap for the person who asks. Look the list up first if you do not know its number.",
			Place:       module.InBoth,
			Run: module.Takes(func(ctx context.Context, req module.Request, asked voted) (string, error) {
				return r.vote(ctx, req.Message.User, asked.Number)
			}),
		}, {
			Name:        "suggest_roadmap",
			Description: "Suggest an item for the roadmap for the person who asks. Your operator approves it before anyone can vote.",
			Place:       module.InBoth,
			Run: module.Takes(func(ctx context.Context, req module.Request, asked suggested) (string, error) {
				return r.suggest(ctx, req.Message, asked.Title, asked.Detail)
			}),
		}},
	}
}

func (r roadmap) told(ctx context.Context) (string, error) {
	wanted, err := r.store.mostWanted(ctx, open, noLimit)
	if err != nil {
		return "", err
	}

	finished, err := r.store.lastSettled(ctx, shipped, toldShipped)
	if err != nil {
		return "", err
	}

	lines := []string{"Nothing is open for votes."}
	if len(wanted) > 0 {
		lines = []string{"Open for votes, the most wanted first:"}
	}

	for _, one := range wanted {
		line := fmt.Sprintf("%d. %s: %s", one.id, one.title, one.backing())
		if one.detail != "" {
			line += " (" + one.detail + ")"
		}

		lines = append(lines, line)
	}

	if len(finished) > 0 {
		lines = append(lines, "Finished last:")
	}

	for _, one := range finished {
		lines = append(lines, "- "+one.title+": "+one.backing())
	}

	return strings.Join(lines, "\n"), nil
}

// vote backs an item for person. Voting for it again changes nothing.
func (r roadmap) vote(ctx context.Context, person messaging.Address, number int64) (string, error) {
	voter, err := r.supporters.find(ctx, person)
	if err != nil {
		return "", err
	}

	if voter == 0 {
		return "", messaging.Refuse("Not counted: only people who chipped in can vote, and this person is not among them.")
	}

	_, err = r.votable(ctx, number)
	if err != nil {
		return "", err
	}

	isCounted, err := r.store.vote(ctx, number, voter, maxVotes)
	if err != nil {
		return "", err
	}

	if !isCounted {
		return "", r.spent(ctx, voter)
	}

	backed, err := r.votable(ctx, number)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("Counted. %q now has %s.", backed.title, backed.backing()), nil
}

// votable returns the open item with number, or why nobody can vote for it.
func (r roadmap) votable(ctx context.Context, number int64) (*wish, error) {
	one, err := r.store.item(ctx, number)
	if err != nil {
		return nil, err
	}

	if one == nil {
		return nil, messaging.Refuse("Not counted: the roadmap has no item %d. Look the list up again.", number)
	}

	switch one.state {
	case open:
		return one, nil
	case proposed:
		return nil, messaging.Refuse("Not counted: %q still waits for the operator to approve it.", one.title)
	default:
		return nil, messaging.Refuse("Not counted: %q is already %s.", one.title, one.state)
	}
}

// spent says which items the voter already backs.
func (r roadmap) spent(ctx context.Context, voter int64) error {
	backed, err := r.store.backedBy(ctx, voter)
	if err != nil {
		return err
	}

	titles := make([]string, 0, len(backed))
	for _, one := range backed {
		titles = append(titles, one.title)
	}

	return messaging.Refuse("Not counted: this person already backs %d open items, which is the most: %s.",
		len(titles), strings.Join(titles, "; "))
}

func (r roadmap) suggest(ctx context.Context, msg messaging.Message, title, detail string) (string, error) {
	proposer, err := r.supporters.find(ctx, msg.User)
	if err != nil {
		return "", err
	}

	if proposer == 0 {
		return "", messaging.Refuse("Not noted: only people who chipped in can suggest, and this person is not among them.")
	}

	err = r.add(ctx, &wish{title: title, detail: detail, state: proposed, since: msg.Time}, proposer)
	if err != nil {
		return "", err
	}

	return "Noted. Nobody can vote for it until the operator approves it. Say so.", nil
}

// add checks a new item and keeps it. Its proposer is 0 for the operator.
func (r roadmap) add(ctx context.Context, item *wish, proposer int64) error {
	item.title, item.detail = strings.TrimSpace(item.title), strings.TrimSpace(item.detail)
	if item.title == "" {
		return messaging.Refuse("The item needs a title.")
	}

	err := module.CheckLength(item.title + item.detail)
	if err != nil {
		return err
	}

	return r.store.add(ctx, item, proposer)
}
