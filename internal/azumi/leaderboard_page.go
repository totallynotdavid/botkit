package azumi

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/board"
	"github.com/risinghq/botkit/internal/cron"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	usualPattern = "*/10 * * * *"
	usualTold    = 6
	maxTold      = 48
	// maxTone is in characters.
	maxTone = 300
)

// newWatchForm and watchForm are what the operator fills in for a group. The page
// shows the fields in this order.
type newWatchForm struct {
	Chat messaging.Address `label:"Group"`

	watchForm //nolint:embeddedstructfieldcheck // The group comes first on the page.
}

type watchForm struct {
	On   bool   `label:"On"`
	When string `about:"Minute, hour, day, month and weekday. */10 * * * * looks every 10 minutes" label:"When to look"`

	unasked.Quiet //nolint:embeddedstructfieldcheck // A page shows the fields in this order.

	Most     int    `about:"From 1 to 48"                                       label:"Times a day at most"`
	News     bool   `label:"Only when the standing changed"`
	Picture  bool   `label:"With a picture of the board"`
	Language string `choices:"Spanish,English"                                  label:"Language"`
	Note     string `about:"How the last line should sound"                     label:"Tone"                optional:"true"`
	Until    string `about:"The last day, such as 2027-01-31. Empty has no end" label:"Until"               optional:"true"`
}

func (l *leaderboard) page() []module.Section {
	return []module.Section{{
		Title: "The board",
		Read:  l.readBoard,
	}, {
		Title: titleGroups,
		About: fmt.Sprintf("The bot tells these groups how the project stands. The times are those of %s.", l.zone),
		Read:  l.read,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, input newWatchForm) (string, error) {
				return saidAdded, l.add(ctx, visit.Now, &input)
			}),
		}},
		RowActions: []module.Action{{
			Label: labelChange,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, chat string, input watchForm) (string, error) {
				return saidSaved, l.change(ctx, visit.Now, messaging.Address(chat), &input)
			}),
		}, {
			Label: "Send now",
			Run: module.Submits(func(ctx context.Context, visit module.Visit, chat string, _ struct{}) (string, error) {
				return "Sent.", l.sendNow(ctx, visit, messaging.Address(chat))
			}),
		}, {
			Label: labelDelete, Confirm: "Tell this group no more?",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				return saidDeleted, l.store.remove(ctx, messaging.Address(chat))
			}),
		}},
	}}
}

// check refuses what cannot be, and returns when the bot stops, in Unix seconds.
func (w *watchForm) check(zone *time.Location) (int64, error) {
	w.Note = strings.Join(strings.Fields(w.Note), " ")

	_, err := cron.Parse(w.When)
	if err != nil {
		return 0, err
	}

	err = w.CheckHours()
	if err != nil {
		return 0, err
	}

	if w.Most < 1 || w.Most > maxTold {
		return 0, messaging.Refuse("The times a day must be from 1 to %d.", maxTold)
	}

	if utf8.RuneCountInString(w.Note) > maxTone {
		return 0, messaging.Refuse("The tone has at most %d characters.", maxTone)
	}

	return endOf(strings.TrimSpace(w.Until), zone)
}

// endOf is when the day ends that written names, or 0 without one.
func endOf(written string, zone *time.Location) (int64, error) {
	if written == "" {
		return 0, nil
	}

	last, err := time.ParseInLocation(time.DateOnly, written, zone)
	if err != nil {
		return 0, messaging.Refuse("%q is no day. Write one like 2027-01-31.", written)
	}

	return last.AddDate(0, 0, 1).Unix(), nil
}

func (l *leaderboard) add(ctx context.Context, now time.Time, input *newWatchForm) error {
	one, err := input.watch(input.Chat, now, l.zone)
	if err != nil {
		return err
	}

	return l.store.add(ctx, one)
}

func (l *leaderboard) change(ctx context.Context, now time.Time, chat messaging.Address, input *watchForm) error {
	one, err := input.watch(chat, now, l.zone)
	if err != nil {
		return err
	}

	return l.store.change(ctx, one)
}

// watch is what the operator filled in, looked at from now on.
func (w *watchForm) watch(chat messaging.Address, now time.Time, zone *time.Location) (*watch, error) {
	ends, err := w.check(zone)
	if err != nil {
		return nil, err
	}

	return &watch{
		Quiet: w.Quiet, chat: chat, isOn: w.On, pattern: w.When, most: w.Most, onlyNews: w.News, picture: w.Picture,
		language: w.Language, note: w.Note, ends: time.Unix(ends, 0), looked: now,
	}, nil
}

// sendNow does not ask whether the bot may speak: the operator wants it to.
func (l *leaderboard) sendNow(ctx context.Context, visit module.Visit, chat messaging.Address) error {
	one, err := l.store.of(ctx, chat)
	if err != nil {
		return err
	}

	return l.announce(ctx, visit.Transport, one, visit.Now, true)
}

func (l *leaderboard) readBoard(ctx context.Context, visit module.Visit) (module.Content, error) {
	stands, err := l.board.Standing(ctx, visit.Now)
	if err != nil {
		return module.Content{Empty: "The board cannot be read now: " + firstOf(err.Error(), maxProblem)}, nil
	}

	words := wordingIn(inEnglish)
	content := module.Content{
		Figures: []module.Figure{
			{Label: "Position", Value: fmt.Sprintf("#%d of %d", stands.Position, stands.Of)},
			{Label: "Votes", Value: fmt.Sprintf("%d of %d", stands.Votes, stands.Total)},
		},
		Empty: strings.Join(words.race(&stands), " "),
	}

	for _, around := range []struct {
		label string
		place *board.Place
	}{{"To pass the next", stands.Next}, {"To be first", stands.First}} {
		if around.place != nil {
			content.Figures = append(content.Figures, module.Figure{Label: around.label, Value: words.toPass(around.place)})
		}
	}

	if !stands.IsCurrent {
		content.Empty += " This is an old count."
	}

	content.Empty = strings.ReplaceAll(content.Empty, "**", "")

	return content, nil
}

func (l *leaderboard) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	watches, err := l.store.all(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{columnGroup, columnNow, "Looks", columnToday, "Last told", "It said", columnProblem},
		Empty:   "No group hears of the board unless someone asks.",
		Values: (&watch{
			Quiet: unasked.UsualQuiet(), isOn: true, pattern: usualPattern, most: usualTold, onlyNews: true, picture: true,
			language: inSpanish,
		}).values(l.zone),
	}

	here := visit.Now.In(l.zone)

	for index := range watches {
		one := &watches[index]

		standing := one.held(here)
		if standing == "" {
			standing = "Ready to tell"
		}

		content.Rows = append(content.Rows, module.Row{
			ID: string(one.chat),
			Cells: []any{
				visit.Chat(ctx, one.chat), standing, one.pattern, fmt.Sprintf("%d of %d", one.toldOn(here), one.most),
				momentOrNever(one.sent), one.saidLast(), one.problem,
			},
			Values: one.values(l.zone),
		})
	}

	return content, nil
}

// saidLast is the standing that the group heard last.
func (w *watch) saidLast() string {
	if w.last.Position == 0 {
		return ""
	}

	return fmt.Sprintf("#%d with %s", w.last.Position, counted(w.last.Votes, "vote"))
}

// values fill in a watchForm.
func (w *watch) values(zone *time.Location) map[string]any {
	return map[string]any{
		"on": w.isOn, "when": w.pattern, "quietFrom": w.QuietFrom, "quietTo": w.QuietTo, "most": w.most,
		"news": w.onlyNews, "picture": w.picture, "language": w.language, fieldNote: w.note, "until": w.lastDay(zone),
	}
}
