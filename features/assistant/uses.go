package assistant

import (
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const (
	// maxUsedInput is in bytes, and maxUsedResult in characters. A file or a web
	// page is long, and each later question of the thread would pay for it again.
	maxUsedInput  = 2000
	maxUsedResult = 500
)

// toolUse is a tool that the model called for an answer. A thread keeps it, because
// the model otherwise denies what it did.
type toolUse struct {
	ID      string          `json:"id"`
	Tool    string          `json:"tool"`
	Input   json.RawMessage `json:"input"`
	Result  string          `json:"result"`
	Refused bool            `json:"refused,omitempty"`
}

// shortened is what a thread keeps of a use.
func (u toolUse) shortened() toolUse {
	if len(u.Input) > maxUsedInput {
		u.Input = json.RawMessage(`{}`)
		u.Result += "\n(What you gave the tool was long and is left out here.)"
	}

	if letters := []rune(u.Result); len(letters) > maxUsedResult {
		u.Result = string(letters[:maxUsedResult]) + "\n(The rest is left out here. Use the tool again to read it.)"
	}

	return u
}

// usesTurns are the calls of an answer and what they returned, as the API wants
// them: all calls in one message, and all results in the next.
func usesTurns(used []toolUse) []anthropic.MessageParam {
	if len(used) == 0 {
		return nil
	}

	calls := make([]anthropic.ContentBlockParamUnion, 0, len(used))
	results := make([]anthropic.ContentBlockParamUnion, 0, len(used))

	for _, made := range used {
		calls = append(calls, anthropic.NewToolUseBlock(made.ID, made.Input, made.Tool))
		results = append(results, anthropic.NewToolResultBlock(made.ID, made.Result, made.Refused))
	}

	return []anthropic.MessageParam{anthropic.NewAssistantMessage(calls...), anthropic.NewUserMessage(results...)}
}

func encodeUses(used []toolUse) (string, error) {
	kept := make([]toolUse, 0, len(used))
	for _, made := range used {
		kept = append(kept, made.shortened())
	}

	encoded, err := json.Marshal(kept)
	if err != nil {
		return "", fmt.Errorf("encode the tools of an answer: %w", err)
	}

	return string(encoded), nil
}

func decodeUses(encoded string) ([]toolUse, error) {
	var used []toolUse

	err := json.Unmarshal([]byte(encoded), &used)
	if err != nil {
		return nil, fmt.Errorf("decode the tools of an answer: %w", err)
	}

	return used, nil
}
