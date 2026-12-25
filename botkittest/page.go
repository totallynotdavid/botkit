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
