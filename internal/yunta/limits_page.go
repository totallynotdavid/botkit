package yunta

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// quota is a limit that the operator gave to one person.
type quota struct {
	person    messaging.Address
	perMinute int
	note      string
}

func (l limits) page() []module.Section {
	type chosen struct {
		Limit int    `about:"How many messages a minute the bot answers" label:"Messages a minute"`
		Note  string `about:"Why, for yourself"                          label:"Note"              optional:"true"`
	}

	return []module.Section{{
		Title: "People",
		About: fmt.Sprintf("Everyone who has written to the bot. Without a limit of their own they get %s a minute, and the supporters (★) %d.",
			counted(l.perMinute, "answer"), l.forSupporters),
		Read: l.read,
		RowActions: []module.Action{{
			Label: "Set limit",
			Run: module.Submits(func(ctx context.Context, visit module.Visit, person string, input chosen) (string, error) {
				if input.Limit < 1 {
					return "", messaging.Refuse("The limit is 1 or more.")
				}

				own := quota{person: messaging.Address(person), perMinute: input.Limit, note: strings.TrimSpace(input.Note)}

				return saidSaved, l.set(ctx, own, visit.Now)
			}),
		}, {
			Label: "Back to default",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, person string, _ struct{}) (string, error) {
				return "Back to the default.", l.unset(ctx, messaging.Address(person))
			}),
		}},
	}}
}

func (l limits) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	quotas, err := l.quotas(ctx)
	if err != nil {
		return module.Content{}, err
	}

	people, err := visit.People(ctx)
	if err != nil {
		return module.Content{}, err
	}

	helped, err := l.supporters.identities(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{Columns: []string{"Person", "A minute", "Note"}, Empty: "Nobody has written to the bot yet."}

	for _, one := range people {
		isSupporter := helped[identityOf(string(one.Address))]

		own, isSet := quotas[one.Address]
		if !isSet {
			own = quota{person: one.Address, perMinute: l.usual(isSupporter)}
		}

		content.Rows = append(content.Rows, own.row(one.Name, isSupporter))

		delete(quotas, one.Address)
	}

	// The kit knows no names from the time before the website was open.
	for _, person := range slices.Sorted(maps.Keys(quotas)) {
		content.Rows = append(content.Rows, quotas[person].row(visit.Person(ctx, person), helped[identityOf(string(person))]))
	}

	return content, nil
}

func (q quota) row(name string, isSupporter bool) module.Row {
	if isSupporter {
		name = "★ " + name
	}

	return module.Row{
		ID: string(q.person), Cells: []any{name, q.perMinute, q.note},
		Values: map[string]any{"limit": q.perMinute, fieldNote: q.note},
	}
}

func (l limits) quotas(ctx context.Context) (map[messaging.Address]quota, error) {
	given, err := module.Read(ctx, l.database, func(rows *sql.Rows) (quota, error) {
		var own quota

		err := rows.Scan(&own.person, &own.perMinute, &own.note)

		return own, err
	}, `SELECT person, per_minute, note FROM yunta_quotas`)
	if err != nil {
		return nil, fmt.Errorf("read the quotas: %w", err)
	}

	quotas := make(map[messaging.Address]quota, len(given))
	for _, own := range given {
		quotas[own.person] = own
	}

	return quotas, nil
}

func (l limits) set(ctx context.Context, own quota, now time.Time) error {
	_, err := l.database.ExecContext(ctx,
		`INSERT OR REPLACE INTO yunta_quotas (person, per_minute, note, updated_at) VALUES (?, ?, ?, ?)`,
		own.person, own.perMinute, own.note, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("save a quota: %w", err)
	}

	return nil
}

func (l limits) unset(ctx context.Context, person messaging.Address) error {
	_, err := l.database.ExecContext(ctx, `DELETE FROM yunta_quotas WHERE person = ?`, person)
	if err != nil {
		return fmt.Errorf("drop a quota: %w", err)
	}

	return nil
}
