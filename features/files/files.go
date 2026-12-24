// Package files is the module that lets an AI answer with a file.
package files

import (
	"context"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const maxName = 60

// New is a module.New.
func New(context.Context, module.Host) (module.Module, error) {
	return module.Module{Name: "files", About: "Sends what the AI writes as a text file, such as a CSV.", Tools: []module.Tool{{
		Name: "send_text_file",
		Description: "Send a text file that you write, when someone asks for a file, a table to open in a " +
			"spreadsheet, or a text to keep. The chat shows the file, so do not repeat what is in it.",
		Place: module.InBoth,
		Run:   module.Takes(send),
	}}}, nil
}

type document struct {
	Name    string `about:"A short name, without the extension"`
	Kind    string `about:"The extension. A table is a csv."    choices:"txt,md,csv,json,html"`
	Content string `about:"The whole text of the file"`
}

func send(ctx context.Context, req module.Request, asked document) (string, error) {
	name := strings.Trim(strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}

		return r
	}, asked.Name), " .-")
	if name == "" || len([]rune(name)) > maxName {
		return "", messaging.Refuse("The name must have 1 to %d characters.", maxName)
	}

	if strings.TrimSpace(asked.Content) == "" {
		return "", messaging.Refuse("The file is empty.")
	}

	err := req.Chat.SendFile(ctx, messaging.File{
		Name: name + "." + asked.Kind, MIME: mimeOf(asked.Kind), Data: []byte(asked.Content),
	})
	if err != nil {
		return "", fmt.Errorf("send the file: %w", err)
	}

	return "Sent.", nil
}

func mimeOf(kind string) string {
	switch kind {
	case "txt":
		return "text/plain"
	case "md":
		return "text/markdown"
	case "json":
		return "application/json"
	default:
		return "text/" + kind
	}
}
