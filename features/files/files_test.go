package files_test

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/files"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func TestAnAISendsAFile(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botkit.Bot{
		Name: "writer", Platforms: []messaging.Platform{discord.Platform()},
		Modules: []module.New{botkittest.Puppet, files.New},
	})

	got := room.Write("ana", `use send_text_file {"name": "../who goes", "kind": "csv", "content": "name\nAna"}`)
	if len(got.Messages) != 2 || got.Messages[0].File == nil {
		t.Fatalf("the bot sent %+v, want a file and what the tool said", got.Messages)
	}

	file := got.Messages[0].File
	if file.Name != "who goes.csv" || file.MIME != "text/csv" || string(file.Data) != "name\nAna" {
		t.Errorf("the bot sent %q, %s: %q", file.Name, file.MIME, file.Data)
	}

	for input, want := range map[string]string{
		`{"name": "a", "kind": "exe", "content": "a"}`:                                                              "error: ",
		`{"name": "/", "kind": "txt", "content": "a"}`:                                                              "error: The name must have",
		`{"name": "a", "kind": "txt", "content": " "}`:                                                              "error: The file is empty.",
		`{"name": "a", "kind": "txt", "content": "` + strings.Repeat("a", messaging.SmallestLimits().File+1) + `"}`: "error: ",
	} {
		if text := room.Write("ana", "use send_text_file "+input).Text(); !strings.HasPrefix(text, want) {
			t.Errorf("%.60s: the tool said %q, want %q", input, text, want)
		}
	}
}
