package ai

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const (
	// maxUsedInput is in bytes, and maxUsedResult in characters. A file or a web
	// page is long, and each later question of the conversation would pay for it
	// again.
	maxUsedInput  = 2000
	maxUsedResult = 500
)

// Use is a tool that the model called for an answer, or a search of the web.
type Use struct {
	ID      string          `json:"id,omitempty"`
	Tool    string          `json:"tool,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Result  string          `json:"result,omitempty"`
	Refused bool            `json:"refused,omitempty"`

	// Searched is what the model looked for on the web. The API runs a search
	// itself, so the other fields of one are empty.
	Searched string `json:"searched,omitempty"`
}

// Uses are the tools of an answer. Keep them with it in a TEXT column, because the
// model otherwise denies what it did.
//
//nolint:recvcheck // A Valuer needs the value, and a Scanner the pointer.
type Uses []Use

// Acted reports whether a tool did something, which can be the whole answer. A
// search of the web never is.
func (u Uses) Acted() bool {
	return slices.ContainsFunc(u, func(made Use) bool { return !made.Refused && made.Searched == "" })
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

// searches tells the model what it searched for, or is empty. The results are not
// kept: they are long, and the answer says what mattered.
func (u Uses) searches() string {
	var searched []string

	for _, made := range u {
		if made.Searched != "" {
			searched = append(searched, strconv.Quote(made.Searched))
		}
	}

	if len(searched) == 0 {
		return ""
	}

	return "(Before you answered this, you searched the web for " + strings.Join(searched, " and ") + ".)"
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
	called := slices.DeleteFunc(slices.Clone(u), func(made Use) bool { return made.Searched != "" })
	if len(called) == 0 {
		return nil
	}

	calls := make([]anthropic.ContentBlockParamUnion, 0, len(called))
	results := make([]anthropic.ContentBlockParamUnion, 0, len(called))

	for _, made := range called {
		calls = append(calls, anthropic.NewToolUseBlock(made.ID, made.Input, made.Tool))
		results = append(results, anthropic.NewToolResultBlock(made.ID, made.Result, made.Refused))
	}

	return []anthropic.MessageParam{anthropic.NewAssistantMessage(calls...), anthropic.NewUserMessage(results...)}
}
