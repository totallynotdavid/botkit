package ai

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const (
	// maxUsedInput is in bytes, and maxUsedResult in characters. A file or a web
	// page is long, and each later question of the conversation would pay for it
	// again.
	maxUsedInput  = 2000
	maxUsedResult = 500
)

// Use is a tool that the model called for an answer.
type Use struct {
	ID      string          `json:"id"`
	Tool    string          `json:"tool"`
	Input   json.RawMessage `json:"input"`
	Result  string          `json:"result"`
	Refused bool            `json:"refused,omitempty"`
}

// Uses are the tools of an answer. Keep them with it in a TEXT column, because the
// model otherwise denies what it did.
//
//nolint:recvcheck // A Valuer needs the value, and a Scanner the pointer.
type Uses []Use

// Acted reports whether a tool did something, which can be the whole answer.
func (u Uses) Acted() bool {
	return slices.ContainsFunc(u, func(made Use) bool { return !made.Refused })
}

// Value implements driver.Valuer.
func (u Uses) Value() (driver.Value, error) {
	if u == nil {
		u = Uses{}
	}

	encoded, err := json.Marshal(u)
	if err != nil {
		return nil, fmt.Errorf("encode the tools of an answer: %w", err)
	}

	return string(encoded), nil
}

var errNotText = errors.New("the tools of an answer are not text")

// Scan implements sql.Scanner.
func (u *Uses) Scan(kept any) error {
	encoded, ok := kept.(string)
	if !ok {
		return fmt.Errorf("%w: %T", errNotText, kept)
	}

	err := json.Unmarshal([]byte(encoded), u)
	if err != nil {
		return fmt.Errorf("decode the tools of an answer: %w", err)
	}

	return nil
}

// shortened is what a conversation keeps of the uses.
func (u Uses) shortened() Uses {
	kept := slices.Clone(u)
	for index := range kept {
		kept[index] = kept[index].shortened()
	}

	return kept
}

func (u Use) shortened() Use {
	if len(u.Input) > maxUsedInput {
		u.Input = json.RawMessage(`{}`)
		u.Result += "\n(What you gave the tool was long and is left out here.)"
	}

	if letters := []rune(u.Result); len(letters) > maxUsedResult {
		u.Result = string(letters[:maxUsedResult]) + "\n(The rest is left out here. Use the tool again to read it.)"
	}

	return u
}

// turns are the calls of an answer and what they returned, as the API wants them:
// all calls in one message, and all results in the next.
func (u Uses) turns() []anthropic.MessageParam {
	if len(u) == 0 {
		return nil
	}

	calls := make([]anthropic.ContentBlockParamUnion, 0, len(u))
	results := make([]anthropic.ContentBlockParamUnion, 0, len(u))

	for _, made := range u {
		calls = append(calls, anthropic.NewToolUseBlock(made.ID, made.Input, made.Tool))
		results = append(results, anthropic.NewToolResultBlock(made.ID, made.Result, made.Refused))
	}

	return []anthropic.MessageParam{anthropic.NewAssistantMessage(calls...), anthropic.NewUserMessage(results...)}
}
