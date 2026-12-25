package yunta

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/risinghq/botkit/internal/cron"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// summaryForm is what the operator fills in for a summary.
type summaryForm struct {
	Source messaging.Address `label:"Group to sum up"`
	Target messaging.Address `label:"Where to send it"`
	When   string            `about:"Minute, hour, day, month and weekday. 0 9 * * 1-5 is 9:00 from Monday to Friday" label:"When"`
	On     bool              `label:"On"`
}

func (s summaries) page() []module.Section {
	return []module.Section{{
		Title: "Summaries",
		About: fmt.Sprintf("The bot keeps what is written in these groups for %d days. The times are those of %s.", keepDays, s.zone),
		Read:  s.read,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, input summaryForm) (string, error) {
				return saidAdded, s.save(ctx, visit, &summary{looked: visit.Now}, input)
			}),
		}},
		RowActions: []module.Action{{
			Label: labelChange,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, row string, input summaryForm) (string, error) {
				found, err := s.query(ctx, `WHERE id = ?`, row)
				if err == nil && len(found) == 0 {
					return "", messaging.Refuse("That summary is gone.")
				}

				if err != nil {
					return "", err
				}

				return saidSaved, s.save(ctx, visit, &found[0], input)
			}),
		}, {
			Label: labelDelete, Confirm: "Send no more of these?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
				_, err := module.Change(ctx, s.database, `DELETE FROM yunta_summaries WHERE id = ?`, row)

				return saidDeleted, err
			}),
		}},
	}}
}

// save writes the form over one. A summary that starts covers the last day, as far as
// the bot kept it and did not sum it up yet.
func (s summaries) save(ctx context.Context, visit module.Visit, one *summary, input summaryForm) error {
	_, err := cron.Parse(input.When)
	if err != nil {
		return err
	}

	if input.On && (!one.isOn || one.source != input.Source) {
		yesterday := visit.Now.Add(-day)

		start, err := s.journal.before(ctx, input.Source, yesterday)
		if err != nil {
			return err
		}

		if one.source != input.Source {
			one.upto, one.since = 0, yesterday
		}

		one.upto = max(one.upto, start)
		if one.since.Before(yesterday) {
			one.since = yesterday
		}
	}

	return s.store(ctx, &summary{
		id: one.id, source: input.Source, name: visit.Chat(ctx, input.Source), target: input.Target, pattern: input.When,
		isOn: input.On, upto: one.upto, since: one.since, looked: visit.Now,
	})
}

func (s summaries) store(ctx context.Context, one *summary) error {
	values := []any{
		one.source, one.name, one.target, one.pattern, one.isOn, one.upto, one.since.Unix(), one.looked.Unix(),
	}
	statement := `
INSERT INTO yunta_summaries (source, source_name, target, pattern, is_on, upto, since, looked) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

	if one.id != 0 {
		statement = `
UPDATE yunta_summaries SET source = ?, source_name = ?, target = ?, pattern = ?, is_on = ?, upto = ?, since = ?, looked = ?
WHERE id = ?`

		values = append(values, one.id)
	}

	_, err := s.database.ExecContext(ctx, statement, values...)
	if err != nil {
		return fmt.Errorf("save a summary: %w", err)
	}

	return nil
}

func (s summaries) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	all, err := s.query(ctx, `ORDER BY source_name, id`)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{columnGroup, "Sent to", columnWhen, "State", "Messages kept", "Last sent", "Last problem"},
		Empty:   "No summaries.",
		Values:  map[string]any{"on": true},
	}

	for index := range all {
		one := &all[index]

		kept, err := s.journal.count(ctx, one.source)
		if err != nil {
			return module.Content{}, err
		}

		content.Rows = append(content.Rows, module.Row{
			ID: strconv.FormatInt(one.id, 10),
			Cells: []any{
				visit.Chat(ctx, one.source), visit.Chat(ctx, one.target), one.pattern, stateOf(one.isOn), kept,
				momentOrNever(one.sent), one.problem,
			},
			Values: map[string]any{"source": one.source, "target": one.target, "when": one.pattern, "on": one.isOn},
		})
	}

	return content, nil
}

func stateOf(isOn bool) string {
	if isOn {
		return "on"
	}

	return "off"
}

// momentOrNever is a cell for a time that is 0 for never.
func momentOrNever(at time.Time) any {
	if at.Unix() <= 0 {
		return "never"
	}

	return at
}
