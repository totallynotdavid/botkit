package module

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/risinghq/botkit/messaging"
)

// Tool is something that an AI in the bot can do for the person it answers. A
// bot without an AI ignores it.
type Tool struct {
	// Name is unique in the bot, such as "add_to_list".
	Name string
	// Description tells the AI what the tool does and when to use it.
	Description string
	// Place is where it works, as for a Command.
	Place Place
	// Unasked is set when the AI may use the tool on its own, when it says
	// something that nobody asked for. There is then no person to act for, so it is
	// only for a tool that looks something up or posts to the chat.
	Unasked bool
	// Does is as for a Command.
	Does []messaging.Action
	// Run does it. Takes makes one.
	Run ToolRun

	isOn   gate
	within *reach
}

// ToolRun is what a Tool does, and the input it takes.
type ToolRun struct {
	properties map[string]any
	required   []string
	use        func(ctx context.Context, req Request, input json.RawMessage) (string, error)
}

// Takes makes a ToolRun that reads what the AI gives it into a T, a struct. Each
// field is a string, an int, a bool, a struct of such fields, or a slice of one of
// those. It goes by its name in lower case or by the one in its json tag. Three
// more tags describe it:
//
//	type change struct {
//		Numbers []int  `about:"The numbers of the items"`
//		To      string `choices:"done,not done"`
//		Note    string `about:"A short text" optional:"true"`
//	}
//
// The AI reads what run returns. It also reads the text of a
// *messaging.RefusalError, and can then try something else. Any other error ends
// the answer. The Request acts for the person who wrote to the AI: Authorize
// checks what that person may do. It has no Args.
//
// Tools that share fields embed a struct with them.
//
// A T of another shape is a programming error, and Takes panics.
func Takes[T any](run func(ctx context.Context, req Request, input T) (string, error)) ToolRun {
	properties, required := inputOf(reflect.TypeFor[T]())

	return ToolRun{
		properties: properties,
		required:   required,
		use: func(ctx context.Context, req Request, raw json.RawMessage) (string, error) {
			var input T

			err := json.Unmarshal(raw, &input)
			if err != nil {
				return "", messaging.Refuse("The input does not match the tool: %v", err)
			}

			err = checkChoices(reflect.ValueOf(input))
			if err != nil {
				return "", err
			}

			return run(ctx, req, input)
		},
	}
}

// inputOf returns the JSON schema of each field of input, and the names of those
// that the AI must give.
func inputOf(input reflect.Type) (properties map[string]any, required []string) {
	properties, required = map[string]any{}, []string{}

	for _, field := range reflect.VisibleFields(input) {
		// The fields of an embedded struct are visible too.
		if field.Anonymous {
			continue
		}

		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" {
			name = strings.ToLower(field.Name)
		}

		properties[name] = describe(field)

		if !isOptional(field) {
			required = append(required, name)
		}
	}

	return properties, required
}

// Schema is the JSON schema of the input: that of each field by name, and the
// names of those that the AI must give.
func (r ToolRun) Schema() (properties map[string]any, required []string) {
	return r.properties, r.required
}

// checkChoices refuses a value that is not among the choices of its field. An AI
// does not always keep to the schema.
func checkChoices(input reflect.Value) error {
	for _, field := range reflect.VisibleFields(input.Type()) {
		value := input.FieldByIndex(field.Index)

		choices := field.Tag.Get("choices")
		if choices == "" || value.Kind() != reflect.String || value.String() == "" && field.Tag.Get("optional") == "true" {
			continue
		}

		if !slices.Contains(strings.Split(choices, ","), value.String()) {
			return messaging.Refuse("%q is not one of: %s.", value, strings.ReplaceAll(choices, ",", ", "))
		}
	}

	return nil
}

// describe returns the JSON schema of field.
func describe(field reflect.StructField) map[string]any {
	schema := schemaOf(field.Type)

	if about := field.Tag.Get("about"); about != "" {
		schema["description"] = about
	}

	if choices := field.Tag.Get("choices"); choices != "" {
		schema["enum"] = strings.Split(choices, ",")
	}

	return schema
}

func schemaOf(kind reflect.Type) map[string]any {
	const name = "type"

	switch kind.Kind() { //nolint:exhaustive // the rest is what a tool cannot take.
	case reflect.String:
		return map[string]any{name: "string"}
	case reflect.Int, reflect.Int64:
		return map[string]any{name: "integer"}
	case reflect.Bool:
		return map[string]any{name: "boolean"}
	case reflect.Slice:
		return map[string]any{name: "array", "items": schemaOf(kind.Elem())}
	case reflect.Struct:
		properties, required := inputOf(kind)

		return map[string]any{name: "object", "properties": properties, "required": required}
	default:
		panic(fmt.Sprintf("module: a tool cannot take a %s", kind))
	}
}

// Toolbox is the tools of all modules of a bot, in the order of the modules.
type Toolbox struct {
	tools   []Tool
	briefs  []brief
	request Request
}

// Tools lists the tools, for the AI to choose from. The list changes when the
// operator switches a module, so read it again for each answer.
func (t Toolbox) Tools() []Tool {
	return slices.DeleteFunc(slices.Clone(t.tools), func(tool Tool) bool { return !tool.isOn() })
}

// Unasked is the toolbox for when nobody asked the AI for anything.
func (t Toolbox) Unasked() Toolbox {
	t.tools = slices.DeleteFunc(slices.Clone(t.tools), func(tool Tool) bool { return !tool.Unasked })

	return t
}

// Has reports whether the AI can use the tool called name now.
func (t Toolbox) Has(name string) bool {
	return slices.ContainsFunc(t.tools, func(tool Tool) bool { return tool.Name == name && tool.isOn() })
}

// Use runs the tool called name for the sender of msg, in the chat of msg.
func (t Toolbox) Use(
	ctx context.Context, msg messaging.Message, chat *messaging.Chat, name string, input json.RawMessage,
) (string, error) {
	tools := t.Tools()

	for index := range tools {
		tool := &tools[index]
		if tool.Name != name {
			continue
		}

		served, err := tool.within.has(ctx, msg.Chat)
		if err != nil {
			return "", err
		}

		if !served {
			break
		}

		req := t.request
		req.Message, req.Chat, req.command = msg, chat, name

		req, err = req.in(tool.Place)
		if err != nil {
			return "", err
		}

		return tool.Run.use(ctx, req, input)
	}

	return "", messaging.Refuse("There is no tool called %q.", name)
}
