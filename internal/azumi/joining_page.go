package azumi

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"time"

	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// newJoinedForm and joinedForm are what the operator fills in for a group. The page
// shows the fields in this order.
type newJoinedForm struct {
	Chat messaging.Address `label:"Group"`

	joinedForm //nolint:embeddedstructfieldcheck // The group comes first on the page.
}

type joinedForm struct {
	On bool `label:"On"`

	unasked.Manners //nolint:embeddedstructfieldcheck // The switch comes first on the page.
}

// sayingsShown is how many times that the bot joined in the page has.
const sayingsShown = 20

func (j joiner) page() []module.Section {
	return []module.Section{{
		Title: titleGroups,
		About: fmt.Sprintf("Here the bot says something without a tag, when it has something to add. "+
			"It keeps what is written in these groups for %d days. The hours are those of %s.", keepDays, j.zone),
		Read: j.read,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, input newJoinedForm) (string, error) {
				return saidAdded, j.add(ctx, visit.Now, &input)
			}),
		}},
		RowActions: []module.Action{{
			Label: labelChange,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, chat string, input joinedForm) (string, error) {
				return saidSaved, j.change(ctx, visit.Now, messaging.Address(chat), &input)
			}),
		}, {
			Label: labelDelete, Confirm: "Stop joining in there, and forget what the bot said?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				return saidDeleted, j.store.remove(ctx, messaging.Address(chat))
			}),
		}},
	}, {
		Title: "What it said",
		Read:  j.readSayings,
	}}
}

func (j joiner) add(ctx context.Context, now time.Time, input *newJoinedForm) error {
	err := input.Check()
	if err != nil {
		return err
	}

	start, err := j.journal.before(ctx, input.Chat, now.Add(-lookBack))
	if err != nil {
		return err
	}

	return j.store.add(ctx, &joined{Manners: input.Manners, chat: input.Chat, isOn: input.On, upto: start})
}

// change has a group that was off begin with the last lookBack.
func (j joiner) change(ctx context.Context, now time.Time, chat messaging.Address, input *joinedForm) error {
	err := input.Check()
	if err != nil {
		return err
	}

	start, err := j.journal.before(ctx, chat, now.Add(-lookBack))
	if err != nil {
		return err
	}

	return j.store.change(ctx, &joined{Manners: input.Manners, chat: chat, isOn: input.On, upto: start})
}

func (j joiner) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	groups, err := j.store.all(ctx)
	if err != nil {
		return module.Content{}, err
	}

	usual := unasked.Usual()
	content := module.Content{
		Columns: []string{columnGroup, columnNow, "New messages", columnToday, "Last looked", "About the chat", columnProblem},
		Empty:   "The bot only speaks when someone tags it.",
		Values:  valuesOf(&usual, true),
	}

	for index := range groups {
		one := &groups[index]

		err := j.see(ctx, one, visit.Now)
		if err != nil {
			return module.Content{}, err
		}

		content.Rows = append(content.Rows, module.Row{
			ID: string(one.chat),
			Cells: []any{
				visit.Chat(ctx, one.chat), j.standing(one, visit.Now), one.New, fmt.Sprintf("%d of %d", one.Spoken, one.Most),
				momentOrNever(one.LookedAt), one.Note, one.problem,
			},
			Values: valuesOf(&one.Manners, one.isOn),
		})
	}

	return content, nil
}

// valuesOf fills in a joinedForm.
func valuesOf(manners *unasked.Manners, isOn bool) map[string]any {
	values := maps.Clone(manners.Values())
	values["on"] = isOn

	return values
}

// standing is what holds the bot back in a group.
func (j joiner) standing(one *joined, now time.Time) string {
	if !one.isOn {
		return "Switched off"
	}

	held := one.Held(&one.Seen, now.In(j.zone))
	if held == "" {
		return "Ready to join in"
	}

	return held
}

func (j joiner) readSayings(ctx context.Context, visit module.Visit) (module.Content, error) {
	said, err := j.store.sayings(ctx, sayingsShown)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{Columns: []string{columnGroup, "Said", columnWhen}, Empty: nothingYet}

	for _, one := range said {
		content.Rows = append(content.Rows, module.Row{
			ID: strconv.FormatInt(one.id, 10), Cells: []any{visit.Chat(ctx, one.chat), one.text, one.at},
		})
	}

	return content, nil
}
