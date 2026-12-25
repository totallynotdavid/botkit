package azumi

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/module"
)

const (
	usageFeature = "usage report"

	// What a call was for.
	forAnswer  = "answer"
	forLooking = "looking at stickers"
	forSpeech  = "speech"
	forVideos  = "reading long videos"
	forPhotos  = "looking at pictures"
	forJoining = "joining in"
	// The summaries that the operator schedules.
	forSummaries = "summaries"
	forCheers    = "leaderboard"

	week = 7 * 24 * time.Hour

	// usageDays is how many bars the chart has, and usageDecimals show a day that
	// cost less than a cent.
	usageDays     = 30
	usageDecimals = 4
)

// usage is what the bot spent on models.
type usage struct {
	store usageStore
	zone  *time.Location
	log   *slog.Logger
}

// spoke is the use of the speech server for a text of so many characters.
func spoke(characters int) *spent {
	return &spent{kind: forSpeech, model: "text to speech", characters: int64(characters)}
}

func (t total) String() string {
	cost := "about $" + fmt.Sprintf("%.2f", t.Cost.Float())
	if t.Cost < ai.Cents(1) {
		cost = "under $0.01"
	}

	said := fmt.Sprintf("%s, %d tokens (%d read, %d of them from the cache, %d written), %s",
		counted(int(t.calls), "call"), t.Input+t.Output, t.Input, t.Cached, t.Output, cost)

	if t.characters > 0 {
		said += fmt.Sprintf("; %d characters spoken, not in the cost", t.characters)
	}

	return said
}

func (u usage) module() module.Module {
	return module.Module{
		Name: usageFeature, About: "Says how much it has been used and what that cost.", Page: u.page(), Glance: u.glance,
		Carries: []module.Cargo{{Title: "Usage and limits", Stays: "They belong to people, and count in every chat."}},
		Tools: []module.Tool{{
			Name: "check_usage",
			Description: "Look up how many tokens you used and what they cost: today, in the last 7 days, and in all. " +
				"It counts every chat. Use it when someone asks, and never guess.",
			Place: module.InBoth,
			Run: module.Takes(func(ctx context.Context, req module.Request, _ struct{}) (string, error) {
				return u.report(ctx, req.Message.Time)
			}),
		}},
	}
}

// count adds what a call took. A failure to do so must not cost what it was for.
func (u usage) count(ctx context.Context, took *spent, at time.Time) {
	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	err := u.store.add(saving, took, at)
	if err != nil {
		u.log.ErrorContext(ctx, "could not count a call of a model", "error", err)
	}
}

// span is a time that a report is about.
type span struct {
	name  string
	since time.Time
}

func (u usage) spans(now time.Time) []span {
	return []span{{columnToday, midnight(now, u.zone, 0)}, {"Last 7 days", now.Add(-week)}, {"In all", time.Unix(0, 0)}}
}

func (u usage) report(ctx context.Context, now time.Time) (string, error) {
	var lines []string

	for _, one := range u.spans(now) {
		sum, err := u.store.between(ctx, one.since, now)
		if err != nil {
			return "", err
		}

		lines = append(lines, one.name+": "+sum.String())
	}

	return strings.Join(lines, "\n"), nil
}

func (u usage) page() []module.Section {
	return []module.Section{
		{Title: "Usage", About: "What the models cost, in every chat together.", Read: u.readDays},
		{Title: "Models", About: "What each model was used for.", Read: u.readModels},
	}
}

// glance says what the models cost, for a page that is about more than that.
func (u usage) glance(ctx context.Context, visit module.Visit) ([]module.Figure, error) {
	figures, err := u.costs(ctx, visit.Now)
	for index := range figures {
		figures[index].Label = "Cost, " + strings.ToLower(figures[index].Label)
	}

	return figures, err
}

func (u usage) costs(ctx context.Context, now time.Time) ([]module.Figure, error) {
	var figures []module.Figure

	for _, one := range u.spans(now) {
		sum, err := u.store.between(ctx, one.since, now)
		if err != nil {
			return nil, err
		}

		figures = append(figures, module.Figure{Label: one.name, Value: "$" + sum.Cost.String()})
	}

	return figures, nil
}

func (u usage) readDays(ctx context.Context, visit module.Visit) (module.Content, error) {
	figures, err := u.costs(ctx, visit.Now)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{Figures: figures, Days: module.Days{Unit: "$", Decimals: usageDecimals}}

	for ago := usageDays - 1; ago >= 0; ago-- {
		day := midnight(visit.Now, u.zone, ago)

		sum, err := u.store.between(ctx, day, midnight(visit.Now, u.zone, ago-1).Add(-time.Second))
		if err != nil {
			return module.Content{}, err
		}

		content.Days.Bars = append(content.Days.Bars, module.Day{Day: day, Amount: sum.Cost.Float()})
	}

	return content, nil
}

func (u usage) readModels(ctx context.Context, _ module.Visit) (module.Content, error) {
	sums, err := u.store.byModel(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"For", "Model", "Calls", "Tokens read", "Tokens written", "Characters", "Cost", "Last"},
		Empty:   "Nothing used yet.",
	}

	for index := range sums {
		sum := &sums[index]

		cost := "$" + sum.Cost.String()
		if sum.characters > 0 {
			cost = "not known"
		}

		content.Rows = append(content.Rows, module.Row{
			ID:    sum.kind + " " + sum.model,
			Cells: []any{sum.kind, sum.model, sum.calls, sum.Input, sum.Output, sum.characters, cost, sum.last},
		})
	}

	return content, nil
}

// midnight is when the day began that lies ago days before now.
func midnight(now time.Time, zone *time.Location, ago int) time.Time {
	today := now.In(zone)

	return time.Date(today.Year(), today.Month(), today.Day()-ago, 0, 0, 0, 0, zone)
}
