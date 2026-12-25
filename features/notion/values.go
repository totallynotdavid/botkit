package notion

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/messaging"
)

const (
	kindTitle    = "title"
	kindText     = "rich_text"
	kindNumber   = "number"
	kindCheckbox = "checkbox"
	kindDate     = "date"
	kindSelect   = "select"
	kindStatus   = "status"
	kindChoices  = "multi_select"

	// maxPiece is the longest text that Notion takes in one piece.
	maxPiece = 2000
)

// richText is text in pieces, each with its own format.
type richText []struct {
	Plain string `json:"plain_text"`
}

func (r richText) String() string {
	var whole strings.Builder

	for _, piece := range r {
		whole.WriteString(piece.Plain)
	}

	return whole.String()
}

type named struct {
	Name string `json:"name"`
}

// value is a cell of a database. Only the field of its type is set.
type value struct {
	Type     string   `json:"type"`
	Title    richText `json:"title"`
	Text     richText `json:"rich_text"`
	Number   *float64 `json:"number"`
	Checkbox bool     `json:"checkbox"`
	Select   named    `json:"select"`
	Status   named    `json:"status"`
	Choices  []named  `json:"multi_select"`
	People   []named  `json:"people"`
	URL      string   `json:"url"`
	Email    string   `json:"email"`
	Phone    string   `json:"phone_number"`
	Date     struct {
		Start string `json:"start"`
		End   string `json:"end"`
	} `json:"date"`
}

func (v value) String() string {
	switch v.Type {
	case kindCheckbox:
		return strconv.FormatBool(v.Checkbox)
	case kindNumber:
		if v.Number == nil {
			return ""
		}

		return strconv.FormatFloat(*v.Number, 'f', -1, 64)
	}

	parts := []string{
		v.Title.String(), v.Text.String(), v.Select.Name, v.Status.Name, v.URL, v.Email, v.Phone, v.Date.Start, v.Date.End,
	}
	for _, one := range slices.Concat(v.Choices, v.People) {
		parts = append(parts, one.Name)
	}

	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), ", ")
}

// describe writes the values of a row, in the order of names.
func (i *item) describe(names []string) string {
	var cells []string

	for _, name := range names {
		if said := i.Values[name].String(); said != "" {
			cells = append(cells, name+": "+said)
		}
	}

	return strings.Join(cells, " | ")
}

func (i *item) kinds() map[string]string {
	kinds := map[string]string{}
	for name := range i.Values {
		kinds[name] = i.Values[name].Type
	}

	return kinds
}

type options struct {
	Options []named `json:"options"`
}

type column struct {
	Type    string  `json:"type"`
	Select  options `json:"select"`
	Status  options `json:"status"`
	Choices options `json:"multi_select"`
}

func (c column) describe() string {
	choices := slices.Concat(c.Select.Options, c.Status.Options, c.Choices.Options)

	names := make([]string, 0, len(choices))
	for _, one := range choices {
		names = append(names, one.Name)
	}

	if len(names) == 0 {
		return c.Type
	}

	return c.Type + ", one of " + strings.Join(names, ", ")
}

// table is a database, as Notion's API has it: a data source.
type table struct {
	ID      string            `json:"id"`
	Title   richText          `json:"title"`
	Columns map[string]column `json:"properties"`
}

// names are those of the columns, the title first.
func (t table) names() []string {
	return slices.SortedFunc(maps.Keys(t.Columns), func(one, other string) int {
		if t.Columns[one].Type == kindTitle {
			return -1
		}

		if t.Columns[other].Type == kindTitle {
			return 1
		}

		return strings.Compare(one, other)
	})
}

func (t table) kinds() map[string]string {
	kinds := map[string]string{}
	for name, column := range t.Columns {
		kinds[name] = column.Type
	}

	return kinds
}

// valuesOf turns "Column=value" into what Notion takes for a column of its kind.
func valuesOf(given []string, kinds map[string]string) (object, error) {
	values := object{}

	for _, pair := range given {
		name, text, _ := strings.Cut(pair, "=")
		name, text = strings.TrimSpace(name), strings.TrimSpace(text)

		kind, ok := kinds[name]
		if !ok {
			return nil, messaging.Refuse("There is no column %q. The columns are: %s.",
				name, strings.Join(slices.Sorted(maps.Keys(kinds)), ", "))
		}

		content, err := contentOf(kind, text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}

		values[name] = object{kind: content}
	}

	if len(values) == 0 {
		return nil, messaging.Refuse("There is no value to write.")
	}

	return values, nil
}

func contentOf(kind, text string) (any, error) {
	switch kind {
	case kindTitle, kindText:
		return piecesOf(text), nil
	case kindCheckbox:
		return slices.Contains([]string{"true", "yes", "1"}, strings.ToLower(text)), nil
	case kindChoices:
		return choicesOf(text), nil
	case kindNumber, kindDate, kindSelect, kindStatus, "url", "email", "phone_number":
		if text == "" {
			return nil, nil //nolint:nilnil // null clears the column.
		}

		return singleOf(kind, text)
	default:
		return nil, messaging.Refuse("The bot cannot write a column of the kind %s.", kind)
	}
}

func singleOf(kind, text string) (any, error) {
	switch kind {
	case kindNumber:
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, messaging.Refuse("%q is not a number.", text)
		}

		return number, nil
	case kindDate:
		return object{"start": text}, nil
	case kindSelect, kindStatus:
		return object{"name": text}, nil
	default:
		return text, nil
	}
}

func piecesOf(text string) []object {
	pieces := []object{}
	for piece := range slices.Chunk([]rune(text), maxPiece) {
		pieces = append(pieces, object{"text": object{"content": string(piece)}})
	}

	return pieces
}

func choicesOf(text string) []object {
	choices := []object{}

	for name := range strings.SplitSeq(text, ",") {
		if name = strings.TrimSpace(name); name != "" {
			choices = append(choices, object{"name": name})
		}
	}

	return choices
}
