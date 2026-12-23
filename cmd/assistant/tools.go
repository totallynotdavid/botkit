package main

import (
	"context"
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/risinghq/botkit/messaging"
)

// caller is where a tool works: the message that led to it, and its chat.
type caller struct {
	msg  messaging.Message
	chat *messaging.Chat
}

// tool is something that the model can do in a chat. The model reads what run
// returns, also when that is a *messaging.RefusalError.
type tool struct {
	definition anthropic.ToolParam
	run        func(ctx context.Context, from caller, input json.RawMessage) (string, error)
}

// schema is the JSON schema of a field.
type schema map[string]any

func typed(kind, about string) schema { return schema{"type": kind, "description": about} }
func aString(about string) schema     { return typed("string", about) }
func aNumber(about string) schema     { return typed("integer", about) }
func aBool(about string) schema       { return typed("boolean", about) }
func oneOf(choices ...string) schema  { return schema{"enum": choices} }

func listOf(each schema) schema { return schema{"type": "array", "items": each} }

// field is one thing that a tool takes.
type field struct {
	name     string
	takes    schema
	optional bool
}

// newTool makes a tool that reads its input into a T.
func newTool[T any](
	name, description string, takes []field,
	run func(ctx context.Context, from caller, input T) (string, error),
) tool {
	properties, required := schema{}, []string{}

	for _, one := range takes {
		properties[one.name] = one.takes

		if !one.optional {
			required = append(required, one.name)
		}
	}

	return tool{
		definition: anthropic.ToolParam{
			Name:        name,
			Description: anthropic.String(description),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: properties, Required: required},
		},
		run: func(ctx context.Context, from caller, raw json.RawMessage) (string, error) {
			var input T

			err := json.Unmarshal(raw, &input)
			if err != nil {
				return "", messaging.Refuse("The input does not match the tool: %v", err)
			}

			return run(ctx, from, input)
		},
	}
}

type tools []tool

func (t tools) definitions() []anthropic.ToolUnionParam {
	all := make([]anthropic.ToolUnionParam, 0, len(t)+1)
	for index := range t {
		all = append(all, anthropic.ToolUnionParam{OfTool: &t[index].definition})
	}

	return all
}

func (t tools) use(ctx context.Context, from caller, name string, input json.RawMessage) (string, error) {
	for index := range t {
		if t[index].definition.Name == name {
			return t[index].run(ctx, from, input)
		}
	}

	return "", messaging.Refuse("There is no tool called %q.", name)
}
