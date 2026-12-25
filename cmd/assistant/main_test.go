package main

import (
	"testing"

	"github.com/risinghq/botkit/botkittest"
)

// Two modules that claim one name, or a table that another module has, stop the
// bot as it starts.
func TestTheBotStartsWithAllItsModules(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, newBot(),
		botkittest.Setting("ASSISTANT_API_KEY", "key"), botkittest.Setting("NOTION_TOKENS", "work=key"))

	if got := room.Write("ana", "!help").Text(); got == "" {
		t.Error("the bot did not answer !help")
	}
}
