package module

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// Section is a part of the page that the bot's website has about a module. The
// website draws it from this description, so a module brings no HTML.
type Section struct {
	// Title is unique in the module.
	Title string
	// About tells the operator in one sentence what the section shows. Optional.
	About string
	// Read returns what the section shows now.
	Read func(ctx context.Context, visit Visit) (Content, error)
	// Picture returns the picture of a row, for a section that shows its rows as
	// pictures. Nil shows them as a table.
	Picture func(ctx context.Context, row string) (messaging.Image, error)
	// Actions are what the operator can do in the section.
	Actions []Action
	// RowActions are what the operator can do with one of the rows.
	RowActions []Action
}

// Content is what a Section shows, in the order of the fields. Every field is
// optional.
type Content struct {
	Figures []Figure
	Days    Days
	// Columns are the titles of the cells of Rows.
	Columns []string
	Rows    []Row
	// Empty is what to say while there are no rows, such as how to add the first.
	Empty string
	// Values fill the forms of the Actions in, by the names of their fields.
	Values map[string]any
}

// Figure is a number that matters.
type Figure struct {
	Label string `json:"label"`
	Value string `json:"value"`
	// Of is the most that Value can be, such as "$3.00". Optional.
	Of string `json:"of,omitempty"`
	// Used is how much of Of is taken, from 0 to 1.
	Used float64 `json:"used,omitempty"`
}

// Days is a chart with a bar for each day, the earliest first.
type Days struct {
	// Unit is "$", "%", or a word such as "answers".
	Unit string
	// Decimals is how many digits an amount shows after the point.
	Decimals int
	Bars     []Day
}

// Day is a bar of Days.
type Day struct {
	Day    time.Time
	Amount float64
}

// Row is a line of a table.
type Row struct {
	// ID tells an action which row it is for.
	ID string
	// Cells are strings, whole numbers and times.
	Cells []any
	// Values fill the form of a row action in, by the names of its fields.
	Values map[string]any
}

// Action is a button.
type Action struct {
	// Label says what it does, such as "Forget". It is unique among the actions of
	// the section, and among those of its rows.
	Label string
	// Confirm is a question to answer before it runs, for what cannot be undone.
	Confirm string
	// Run does it. Submits makes one.
	Run ActionRun
}

// ActionRun is what an Action does, and the form it shows first.
type ActionRun struct {
	fields []Field
	submit func(ctx context.Context, visit Visit, row string, input json.RawMessage) (string, error)
}

// Field is one input of the form of an Action.
type Field struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Hint     string   `json:"hint,omitempty"`
	Kind     string   `json:"kind"`
	Choices  []string `json:"choices,omitempty"`
	Optional bool     `json:"optional,omitempty"`
}

// The kinds of a Field.
const (
	FieldText   = "text"
	FieldNumber = "number"
	FieldSwitch = "switch"
	FieldChoice = "choice"
	FieldChat   = "chat"
	FieldSecret = "secret"
)

// Secret is a field of a form for a key or a password. The website does not show
// what is typed into it. Keep it with Host.Vault.
type Secret string

// Submits makes an ActionRun whose form has the fields of T, a struct. A field is
// a string, an int, a bool, a Secret or a messaging.Address, which is one of the
// chats that the bot knows. The tags choices, about and optional work as they do for Takes,
// and label names the input:
//
//	type tone struct {
//		Chat messaging.Address `label:"Chat"`
//		Tone string            `label:"How to sound" about:"In a few words"`
//	}
//
// Forms that share fields embed a struct with them. A struct without fields has
// no form. The row is the ID of the Row, or empty for
// an action of the section. The operator reads what run returns, and the text of a
// *messaging.RefusalError.
//
// A T of another shape is a programming error, and Submits panics.
func Submits[T any](run func(ctx context.Context, visit Visit, row string, input T) (string, error)) ActionRun {
	action := ActionRun{
		fields: []Field{},
		submit: func(ctx context.Context, visit Visit, row string, raw json.RawMessage) (string, error) {
			var input T

			err := json.Unmarshal(raw, &input)
			if err != nil {
				return "", messaging.Refuse("The form is not filled in right: %v", err)
			}

			err = checkForm(reflect.ValueOf(input))
			if err != nil {
				return "", err
			}

			return run(ctx, visit, row, input)
		},
	}

	for _, field := range inputsOf(reflect.TypeFor[T]()) {
		action.fields = append(action.fields, fieldOf(field))
	}

	return action
}

// inputsOf returns the fields of a form, with those of the structs it embeds.
func inputsOf(form reflect.Type) []reflect.StructField {
	return slices.DeleteFunc(reflect.VisibleFields(form), func(field reflect.StructField) bool { return field.Anonymous })
}

// Fields are the inputs of the form. Without any, the action runs at once.
func (r ActionRun) Fields() []Field { return r.fields }

// Submit runs the action with a filled form, and returns what to tell the operator.
func (r ActionRun) Submit(ctx context.Context, visit Visit, row string, input json.RawMessage) (string, error) {
	return r.submit(ctx, visit, row, input)
}

func checkForm(input reflect.Value) error {
	for _, field := range inputsOf(input.Type()) {
		value := input.FieldByIndex(field.Index)
		if value.Kind() == reflect.String && strings.TrimSpace(value.String()) == "" && !isOptional(field) {
			return messaging.Refuse("%s is empty.", fieldOf(field).Label)
		}
	}

	return checkChoices(input)
}

func fieldOf(field reflect.StructField) Field {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	if name == "" {
		name = strings.ToLower(field.Name)
	}

	described := Field{
		Name: name, Label: field.Tag.Get("label"), Hint: field.Tag.Get("about"), Kind: kindOf(field),
		Optional: isOptional(field),
	}

	if described.Label == "" {
		described.Label = field.Name
	}

	if described.Kind == FieldChoice {
		described.Choices = strings.Split(field.Tag.Get("choices"), ",")
	}

	return described
}

func kindOf(field reflect.StructField) string {
	switch {
	case field.Type == reflect.TypeFor[messaging.Address]():
		return FieldChat
	case field.Type == reflect.TypeFor[Secret]():
		return FieldSecret
	case field.Tag.Get("choices") != "":
		return FieldChoice
	}

	switch field.Type.Kind() { //nolint:exhaustive // the rest is what a form cannot take.
	case reflect.String:
		return FieldText
	case reflect.Int, reflect.Int64:
		return FieldNumber
	case reflect.Bool:
		return FieldSwitch
	default:
		panic(fmt.Sprintf("module: a form cannot take a %s", field.Type))
	}
}

// Page is what the website has about a feature.
type Page struct {
	Feature  string
	Sections []Section
}

// Glance is what the website shows about a feature on its first page.
type Glance struct {
	Feature string
	Read    func(ctx context.Context, visit Visit) ([]Figure, error)
}

func (a *assembly) glance(built *Module) {
	if built.Glance == nil {
		return
	}

	if built.Name == "" {
		panic("module: a module with a glance needs a name")
	}

	a.glances = append(a.glances, Glance{Feature: built.Name, Read: built.Glance})
}

// page adds the page of a module, and panics when two sections or two actions
// would share an address.
func (a *assembly) page(built *Module) {
	if len(built.Page) == 0 {
		return
	}

	if built.Name == "" {
		panic("module: a module with a page needs a name")
	}

	titles := map[string]bool{}

	for index := range built.Page {
		section := &built.Page[index]
		if titles[section.Title] {
			panic(fmt.Sprintf("module: two sections of %s are called %q", built.Name, section.Title))
		}

		titles[section.Title] = true

		checkLabels(built.Name, section.Actions)
		checkLabels(built.Name, section.RowActions)
	}

	a.pages = append(a.pages, Page{Feature: built.Name, Sections: built.Page})
}

func checkLabels(name string, actions []Action) {
	labels := map[string]bool{}

	for _, action := range actions {
		if labels[action.Label] {
			panic(fmt.Sprintf("module: two actions of a section of %s are called %q", name, action.Label))
		}

		labels[action.Label] = true
	}
}

func isOptional(field reflect.StructField) bool { return field.Tag.Get("optional") == "true" }
