package azumi

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// newRemovalsForm is what the operator fills in for one more group.
type newRemovalsForm struct {
	Chat messaging.Address `label:"Group"`

	removalRules //nolint:embeddedstructfieldcheck // The group comes first on the page.
}

// removalsShown is how many entries of the log the page has.
const removalsShown = 20

func (r *removals) page() []module.Section {
	return []module.Section{{
		Title: titleGroups,
		About: "Here the bot can remove people. The bot has to be an admin of the group, and never removes another admin.",
		Read:  r.read,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, input newRemovalsForm) (string, error) {
				return saidAdded, r.add(ctx, &input)
			}),
		}},
		RowActions: []module.Action{{
			Label: labelChange,
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, input removalRules) (string, error) {
				return saidSaved, r.change(ctx, messaging.Address(chat), &input)
			}),
		}, {
			Label: labelDelete, Confirm: "Stop removing people there? What the bot did stays in the list below.",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				_, err := module.Change(ctx, r.database, `DELETE FROM azumi_removals WHERE chat = ?`, chat)

				return saidDeleted, err
			}),
		}},
	}, {
		Title: "What it did",
		About: "Removals, warnings and refusals, with who asked and why.",
		Read:  r.readLog,
	}}
}

func (r *removals) add(ctx context.Context, input *newRemovalsForm) error {
	err := input.check()
	if err != nil {
		return err
	}

	isNew, err := module.Change(ctx, r.database, `
INSERT INTO azumi_removals (chat, is_on, on_request, on_own, warns_first, warn_hours, most, note)
VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (chat) DO NOTHING`,
		input.Chat, input.On, input.OnRequest, input.OnOwn, input.WarnFirst, input.WarnHours, input.Most, input.Note)
	if err == nil && !isNew {
		return messaging.Refuse("That group is in the list already. Change it there.")
	}

	return err
}

func (r *removals) change(ctx context.Context, chat messaging.Address, input *removalRules) error {
	err := input.check()
	if err != nil {
		return err
	}

	isThere, err := module.Change(ctx, r.database, `
UPDATE azumi_removals SET is_on = ?, on_request = ?, on_own = ?, warns_first = ?, warn_hours = ?, most = ?, note = ?
WHERE chat = ?`,
		input.On, input.OnRequest, input.OnOwn, input.WarnFirst, input.WarnHours, input.Most, input.Note, chat)
	if err == nil && !isThere {
		return messaging.Refuse("That group is gone from the list.")
	}

	return err
}

func (r *removals) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	groups, err := r.query(ctx, `ORDER BY chat`)
	if err != nil {
		return module.Content{}, err
	}

	usual := usualRemovals()
	content := module.Content{
		Columns: []string{columnGroup, "State", "Who decides", "Warning", "Last 24 hours", "About the group"},
		Empty:   "The bot removes nobody.",
		Values:  usual.values(),
	}

	for index := range groups {
		one := &groups[index]

		removed, err := r.count(ctx, one.chat, "", outcomeRemoved, visit.Now.Add(-removalsSpan))
		if err != nil {
			return module.Content{}, err
		}

		content.Rows = append(content.Rows, module.Row{
			ID: string(one.chat),
			Cells: []any{
				visit.Chat(ctx, one.chat), stateOf(one.On), one.whoDecides(), one.warning(),
				fmt.Sprintf("%d of %d", removed, one.Most), one.Note,
			},
			Values: one.values(),
		})
	}

	return content, nil
}

// values fills in the form.
func (r *removalRules) values() map[string]any {
	return map[string]any{
		"on": r.On, "onRequest": r.OnRequest, "onOwn": r.OnOwn, "warnFirst": r.WarnFirst,
		"warnHours": r.WarnHours, "most": r.Most, fieldNote: r.Note,
	}
}

func (r *removalRules) whoDecides() string {
	switch {
	case r.OnRequest && r.OnOwn:
		return "An admin, or the bot itself"
	case r.OnRequest:
		return "An admin"
	case r.OnOwn:
		return "The bot itself"
	default:
		return "Nobody"
	}
}

func (r *removalRules) warning() string {
	if !r.OnOwn || !r.WarnFirst {
		return "None"
	}

	return fmt.Sprintf("First, for %d hours", r.WarnHours)
}

func (r *removals) readLog(ctx context.Context, visit module.Visit) (module.Content, error) {
	type entry struct {
		id, at                      int64
		chat, person                messaging.Address
		name, askedBy, outcome, why string
	}

	entries, err := module.Read(ctx, r.database, func(rows *sql.Rows) (entry, error) {
		var one entry

		err := rows.Scan(&one.id, &one.chat, &one.person, &one.name, &one.askedBy, &one.outcome, &one.why, &one.at)

		return one, err
	}, `
SELECT id, chat, person, name, asked_by, outcome, why, at FROM azumi_removal_log ORDER BY id DESC LIMIT ?`, removalsShown)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{columnWhen, columnGroup, "Person", "Outcome", "Why", "Asked by"}, Empty: nothingYet,
	}

	for index := range entries {
		one := &entries[index]

		content.Rows = append(content.Rows, module.Row{
			ID: strconv.FormatInt(one.id, 10),
			Cells: []any{
				time.Unix(one.at, 0), visit.Chat(ctx, one.chat), cmp.Or(one.name, visit.Person(ctx, one.person)),
				one.outcome, one.why, cmp.Or(one.askedBy, "nobody"),
			},
		})
	}

	return content, nil
}
