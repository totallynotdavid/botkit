package botkittest_test

import (
	"context"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// screening deletes and bans for a message that says spam, and answers !ping.
func screening(context.Context, module.Host) (module.Module, error) {
	return module.Module{
		Name:  "screening",
		About: "Removes messages that say spam.",
		Screen: func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (bool, error) {
			if !strings.Contains(msg.Text, "spam") {
				return true, nil
			}

			community, err := chat.Community()
			if err != nil {
				return true, err
			}

			if bans, ok := community.(messaging.Bans); ok {
				err = bans.Ban(ctx, msg.Community, msg.User, "spam")
				if err != nil {
					return false, err
				}
			}

			return false, chat.Delete(ctx)
		},
		Commands: []module.Command{{
			Name: "ping", Description: "Answers.",
			Run: func(ctx context.Context, req module.Request) error { return req.Chat.Send(ctx, "pong") },
		}},
	}, nil
}

func TestAScreenStopsAMessageBeforeItsCommand(t *testing.T) {
	t.Parallel()

	room := botkittest.NewServer(t, botkit.Bot{
		Name: "screened", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{screening},
	})

	answer := room.Write("ana", "!ping spam")
	if !answer.Deleted || answer.Text() != "" {
		t.Errorf("deleted = %v, the bot said %q; want the message deleted and no answer", answer.Deleted, answer.Text())
	}

	if len(answer.Banned) != 1 || answer.Banned[0] != "ana" {
		t.Errorf("banned %v, want ana", answer.Banned)
	}

	kept := room.Write("luis", "!ping")
	if kept.Deleted || kept.Text() != "pong" {
		t.Errorf("deleted = %v, the bot said %q; want pong", kept.Deleted, kept.Text())
	}
}
