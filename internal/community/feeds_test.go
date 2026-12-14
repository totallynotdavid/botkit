package community_test

import (
	"maps"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const news = "The final is on Friday"

func (p *towns) wantArrived(t *testing.T, community messaging.Address, want map[messaging.Address]string) answer {
	t.Helper()

	arrived, got := p.announces(t, community)
	if !maps.Equal(arrived, want) {
		t.Errorf("the announcement of %s arrived as %v, want %v", community, arrived, want)
	}

	return got
}

// The community is on one service and the feed on the other.
func TestAnAnnouncementAlsoGoesToTheFeedsOfACommunity(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)

	wantText(t, "connect", chat.owner(t, fake.Community, "!connect "+feedLinks+openFeed), "the channel open")
	chat.connect(t, fake.Community, club)
	// A feed that is connected again is still one feed.
	chat.owner(t, fake.Community, "!connect "+feedLinks+openFeed)

	wantText(t, "connections", chat.owner(t, fake.Community, connections),
		"1. "+string(club)+"\n2. the channel open\nUse")

	chat.wantArrived(t, fake.Community, map[messaging.Address]string{
		newsOf(fake.Community): news,
		newsOf(club):           "News from " + string(fake.Community) + ":\n" + news,
		feedAddress(openFeed):  news,
	})

	// The feed is of one community, and not of those connected to it.
	chat.wantNews(t, club, fake.Community)

	wantText(t, "disconnect", chat.owner(t, fake.Community, "!disconnect 2"), "no longer posts in the channel open")
	chat.wantNews(t, fake.Community, club)
}

func TestAnAnnouncementNamesTheFeedsItDidNotReach(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.owner(t, club, "!connect "+feedLinks+closedFeed)
	chat.owner(t, club, "!connect "+feedLinks+openFeed)

	got := chat.wantArrived(t, club, map[messaging.Address]string{newsOf(club): news, feedAddress(openFeed): news})
	wantText(t, "announce", got, "posted it here", "the channel closed: I am no longer an admin of that channel.")
}

func TestOnlyTheOwnerOfTheBotUsesAFeedOfItsAccount(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)

	for _, command := range []string{
		"!connect " + feedLinks + ownFeed,
		"!post daily 14:00 " + feedLinks + ownFeed + " News",
	} {
		wantText(t, command, chat.from(t, admin, club, command), "belongs to the bot's own account")
	}

	wantText(t, "a feed open to all", chat.from(t, admin, club, "!connect "+feedLinks+openFeed), "the channel open")
	wantText(t, "connect", chat.owner(t, club, "!connect "+feedLinks+ownFeed), "the channel ours")

	// The owner connected it, so the admins of the community now reach it.
	before := len(chat.phone.Sent())
	chat.from(t, admin, club, announcement)

	reached := false
	for _, sent := range chat.phone.Sent()[before:] {
		reached = reached || sent.To == feedAddress(ownFeed)
	}

	if !reached {
		t.Error("an announcement by an admin did not reach the feed the owner connected")
	}
}

func TestAGroupThatJoinsACommunityLosesItsFeeds(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.owner(t, club, "!connect "+feedLinks+openFeed)

	// The second time, the group is back on its own.
	for _, community := range []messaging.Address{"whole@phone", club} {
		got := chat.tell(t, chat.phone, messaging.Message{
			Sender: fake.Owner, Chat: club, Community: community, Group: true, Text: connections,
		})
		wantText(t, "connections in "+string(community), got, "connected to nothing")
	}
}
