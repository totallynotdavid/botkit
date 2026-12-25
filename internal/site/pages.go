package site

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/risinghq/botkit/module"
)

type botView struct {
	Name     string        `json:"name"`
	Features []featureView `json:"features"`
	// Moves is set when the bot keeps something that can go to another chat.
	Moves bool `json:"moves,omitempty"`
}

type featureView struct {
	Name  string `json:"name"`
	About string `json:"about"`
	Of    string `json:"of,omitempty"`
	// Fixed and Needs are for a feature without a switch.
	Fixed bool   `json:"fixed,omitempty"`
	Needs string `json:"needs,omitempty"`
	On    bool   `json:"on"`
	// Page is set when there is more to see than the switch.
	Page bool `json:"page"`
}

type pageView struct {
	Sections []sectionView `json:"sections"`
	// Chats are the choices of a field for a chat, when the page has one.
	Chats []module.NamedChat `json:"chats,omitempty"`
}

type sectionView struct {
	Title      string          `json:"title"`
	About      string          `json:"about,omitempty"`
	Figures    []module.Figure `json:"figures,omitempty"`
	Days       *daysView       `json:"days,omitempty"`
	Columns    []string        `json:"columns,omitempty"`
	Rows       []rowView       `json:"rows"`
	Empty      string          `json:"empty,omitempty"`
	Pictures   bool            `json:"pictures,omitempty"`
	Values     map[string]any  `json:"values,omitempty"`
	Actions    []actionView    `json:"actions,omitempty"`
	RowActions []actionView    `json:"rowActions,omitempty"`
}

type daysView struct {
	Unit     string    `json:"unit"`
	Decimals int       `json:"decimals"`
	Bars     []dayView `json:"bars"`
}

type dayView struct {
	Day    string  `json:"day"`
	Amount float64 `json:"amount"`
}

type rowView struct {
	ID     string         `json:"id"`
	Cells  []any          `json:"cells"`
	Values map[string]any `json:"values,omitempty"`
}

type actionView struct {
	Label   string         `json:"label"`
	Confirm string         `json:"confirm,omitempty"`
	Fields  []module.Field `json:"fields"`
}

func (s *site) describe(*http.Request) (any, error) {
	view := botView{Name: s.bot.Name, Features: []featureView{}, Moves: s.bot.Carrier.CanCarry()}

	for _, feature := range s.bot.Switches.List() {
		view.Features = append(view.Features, featureView{
			Name: feature.Name, About: feature.About, Of: feature.Of, Fixed: feature.Fixed, Needs: feature.Needs,
			On: feature.On, Page: s.sections(feature.Name) != nil,
		})
	}

	return view, nil
}

func (s *site) turn(request *http.Request) (any, error) {
	wanted, err := read[struct {
		On bool `json:"on"`
	}](request)
	if err != nil {
		return nil, err
	}

	name := request.PathValue("feature")

	err = s.bot.Switches.Set(request.Context(), name, wanted.On)
	if err != nil {
		return nil, fmt.Errorf("turn %s: %w", name, err)
	}

	s.log.InfoContext(request.Context(), "feature switched on the website", "feature", name, "on", wanted.On)

	return s.describe(request)
}

func (s *site) sections(feature string) []module.Section {
	for _, page := range s.bot.Pages {
		if page.Feature == feature {
			return page.Sections
		}
	}

	return nil
}

func (s *site) section(request *http.Request) (module.Section, error) {
	for _, section := range s.sections(request.PathValue("feature")) {
		if section.Title == request.PathValue("section") {
			return section, nil
		}
	}

	return module.Section{}, errNotFound
}

func (s *site) page(request *http.Request) (any, error) {
	sections := s.sections(request.PathValue("feature"))
	if sections == nil {
		return nil, errNotFound
	}

	view := pageView{Sections: make([]sectionView, 0, len(sections))}
	visit := s.bot.Visit()

	for _, section := range sections {
		content, err := section.Read(request.Context(), visit)
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", section.Title, err)
		}

		view.Sections = append(view.Sections, viewOf(section, content))
	}

	if slices.ContainsFunc(view.Sections, asksForChat) {
		chats, err := visit.Chats(request.Context())
		if err != nil {
			return nil, fmt.Errorf("list the chats: %w", err)
		}

		view.Chats = chats
	}

	return view, nil
}

func asksForChat(section sectionView) bool {
	return slices.ContainsFunc(slices.Concat(section.Actions, section.RowActions), func(action actionView) bool {
		return slices.ContainsFunc(action.Fields, func(field module.Field) bool { return field.Kind == module.FieldChat })
	})
}

func viewOf(section module.Section, content module.Content) sectionView {
	view := sectionView{
		Title: section.Title, About: section.About, Figures: content.Figures, Columns: content.Columns,
		Rows: make([]rowView, 0, len(content.Rows)), Empty: content.Empty, Pictures: section.Picture != nil,
		Values: content.Values, Actions: viewsOf(section.Actions), RowActions: viewsOf(section.RowActions),
	}

	if days := content.Days; len(days.Bars) > 0 {
		view.Days = &daysView{Unit: days.Unit, Decimals: days.Decimals}

		for _, day := range days.Bars {
			view.Days.Bars = append(view.Days.Bars, dayView{Day: day.Day.Format(time.DateOnly), Amount: day.Amount})
		}
	}

	for _, row := range content.Rows {
		cells := make([]any, 0, len(row.Cells))
		for _, cell := range row.Cells {
			cells = append(cells, cellOf(cell))
		}

		view.Rows = append(view.Rows, rowView{ID: row.ID, Cells: cells, Values: row.Values})
	}

	return view
}

// cellOf marks a time, which the browser shows in its own timezone.
func cellOf(cell any) any {
	at, isTime := cell.(time.Time)
	if isTime {
		return map[string]string{"at": at.UTC().Format(time.RFC3339)}
	}

	return cell
}

func viewsOf(actions []module.Action) []actionView {
	views := make([]actionView, 0, len(actions))
	for _, action := range actions {
		views = append(views, actionView{Label: action.Label, Confirm: action.Confirm, Fields: action.Run.Fields()})
	}

	return views
}

// act runs an action, and returns what to tell the operator.
func (s *site) act(request *http.Request) (any, error) {
	section, err := s.section(request)
	if err != nil {
		return nil, err
	}

	form, err := read[struct {
		Row   *string         `json:"row"`
		Input json.RawMessage `json:"input"`
	}](request)
	if err != nil {
		return nil, err
	}

	actions, row := section.Actions, ""
	if form.Row != nil {
		actions, row = section.RowActions, *form.Row
	}

	label := request.PathValue("action")

	index := slices.IndexFunc(actions, func(action module.Action) bool { return action.Label == label })
	if index < 0 {
		return nil, errNotFound
	}

	said, err := actions[index].Run.Submit(request.Context(), s.bot.Visit(), row, form.Input)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}

	s.log.InfoContext(request.Context(), "action on the website",
		"feature", request.PathValue("feature"), "section", section.Title, "action", label)

	return map[string]string{"said": cmp.Or(said, "Done.")}, nil
}

// picture sends the picture of the row in the query, which has any characters.
func (s *site) picture(writer http.ResponseWriter, request *http.Request) {
	section, err := s.section(request)
	if err == nil && section.Picture == nil {
		err = errNotFound
	}

	if err != nil {
		s.fail(writer, request, err)

		return
	}

	image, err := section.Picture(request.Context(), request.URL.Query().Get("row"))
	if err != nil {
		s.fail(writer, request, err)

		return
	}

	// Another type, such as SVG, could run a script as the website.
	if !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "image/gif"}, image.MIME) {
		s.fail(writer, request, errNotFound)

		return
	}

	writer.Header().Set("Content-Type", image.MIME)
	writer.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(image.Data))
}
