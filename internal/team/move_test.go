package team_test

import (
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

func TestTasksFollowAGroupIntoACommunity(t *testing.T) {
	t.Parallel()

	const group messaging.Address = "group"

	chat := start(t)
	from := func(community messaging.Address, text string) answer {
		return chat.tell(t, chat.Client, messaging.Message{
			Chat: group, Sender: fake.Owner, Group: true, Community: community, Text: text,
		})
	}

	wantText(t, "a task in a group of its own", from(group, "!task @ana Send the invoice"), "!done 1")
	wantText(t, "the list once the group is linked", from(fake.Community, open), "Send the invoice")
	wantReaction(t, "done once the group is linked", from(fake.Community, "!done 1"), done)
}
