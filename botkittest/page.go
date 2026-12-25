package botkittest

import (
	"encoding/json"
	"errors"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// Page is what the website shows now in the section title of the page of a
// feature. The bot needs no website for it.
func (r *Room) Page(feature, title string) module.Content {
	r.t.Helper()

	content, err := r.section(feature, title).Read(r.jobs.ctx, r.visit())
	if err != nil {
		r.t.Fatalf("botkittest: read %q of %s: %v", title, feature, err)
	}

	return content
}

// Front is the public page of the bot as it would be written now, as HTML.
func (r *Room) Front() string {
	r.t.Helper()

	if r.jobs.built.Front == nil {
		r.t.Fatal("botkittest: the bot has no front page")
	}

	page, err := r.jobs.built.Front.Write(r.jobs.ctx)
	if err != nil {
		r.t.Fatalf("botkittest: write the front page: %v", err)
	}

	return string(page)
}

// Glance is what the overview of the website shows now of a feature.
func (r *Room) Glance(feature string) []module.Figure {
	r.t.Helper()

	for _, glance := range r.jobs.built.Glances {
		if glance.Feature != feature {
			continue
		}

		figures, err := glance.Read(r.jobs.ctx, r.visit())
		if err != nil {
			r.t.Fatalf("botkittest: glance at %s: %v", feature, err)
		}

		return figures
	}

	r.t.Fatalf("botkittest: %s has nothing on the overview", feature)

	return nil
}

// Press presses the button label in a section, as the operator, and returns what
// the website answers. The row is the ID of the row with the button, or empty for
// a button of the section. The input is the filled form, as JSON.
func (r *Room) Press(feature, title, label, row, input string) string {
	r.t.Helper()

	section := r.section(feature, title)

	actions := section.Actions
	if row != "" {
		actions = section.RowActions
	}

	for _, action := range actions {
		if action.Label != label {
			continue
		}

		said, err := action.Run.Submit(r.jobs.ctx, r.visit(), row, json.RawMessage(input))
		if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
			return refusal.Text
		}

		if err != nil {
			r.t.Fatalf("botkittest: press %q in %q of %s: %v", label, title, feature, err)
		}

		return said
	}

	r.t.Fatalf("botkittest: there is no button %q in %q of %s", label, title, feature)

	return ""
}

// Switch turns a feature on or off, as the operator does on the website.
func (r *Room) Switch(feature string, isOn bool) {
	r.t.Helper()

	err := r.jobs.built.Switches.Set(r.jobs.ctx, feature, isOn)
	if err != nil {
		r.t.Fatalf("botkittest: switch %s: %v", feature, err)
	}
}

// Loads is what a chat has of a cargo, such as "Reminders", by its labels.
func (r *Room) Loads(title string, chat messaging.Address) []string {
	r.t.Helper()

	loads := r.loads(title, chat)
	labels := make([]string, 0, len(loads))

	for _, load := range loads {
		labels = append(labels, load.Label)
	}

	return labels
}

// Carry makes trip with the thing of a cargo that has the label, as the operator
// does on the website, and returns what the website answers: nothing, or why the
// thing stays.
func (r *Room) Carry(title, label string, trip module.Trip) string {
	r.t.Helper()

	for _, load := range r.loads(title, trip.From) {
		if load.Label != label {
			continue
		}

		trip.Load = load.ID

		err := r.jobs.built.Carrier.Carry(r.jobs.ctx, title, trip)
		if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
			return refusal.Text
		}

		if err != nil {
			r.t.Fatalf("botkittest: carry %q of %s: %v", label, title, err)
		}

		return ""
	}

	r.t.Fatalf("botkittest: %s has no %q in %s", trip.From, label, title)

	return ""
}

func (r *Room) loads(title string, chat messaging.Address) []module.Load {
	r.t.Helper()

	for _, one := range r.jobs.built.Carrier.Cargo {
		if one.Title != title || one.List == nil {
			continue
		}

		loads, err := one.List(r.jobs.ctx, chat)
		if err != nil {
			r.t.Fatalf("botkittest: list %s: %v", title, err)
		}

		return loads
	}

	r.t.Fatalf("botkittest: there is no cargo %q", title)

	return nil
}

func (r *Room) section(feature, title string) module.Section {
	r.t.Helper()

	for _, page := range r.jobs.built.Pages {
		for _, section := range page.Sections {
			if page.Feature == feature && section.Title == title {
				return section
			}
		}
	}

	r.t.Fatalf("botkittest: %s has no section %q", feature, title)

	return module.Section{}
}

func (r *Room) visit() module.Visit { return r.jobs.built.Visit(r.jobs.transport, r.Now()) }
