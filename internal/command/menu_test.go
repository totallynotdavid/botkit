package command_test

import (
	"reflect"
	"testing"

	"github.com/totallynotdavid/botkit/internal/command"
	"github.com/totallynotdavid/botkit/messaging"
)

func TestEveryCommandIsListedWithWhatItTakes(t *testing.T) {
	t.Parallel()

	got := map[string][]messaging.Param{}

	for _, spec := range command.NewRouter("!", newService(t), echo{}, broken{}).ListCommands() {
		if spec.Typed != "!"+spec.Name {
			t.Errorf("%s is typed %q, want the router's prefix", spec.Name, spec.Typed)
		}

		got[spec.Name] = spec.Params
	}

	if len(got["help"]) != 1 {
		t.Errorf("help takes %v, want the command's name", got["help"])
	}

	delete(got, "help")

	// echo declares no parameters, so its usage becomes one free text.
	want := map[string][]messaging.Param{brokenName: nil, echoName: {{Name: "text", Description: "<text>"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("commands take %v, want %v", got, want)
	}
}
