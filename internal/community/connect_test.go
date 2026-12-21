package community_test

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/bot/hub"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	club  messaging.Address = "club@phone"
	rival messaging.Address = "rival@phone"
	admin messaging.Address = "admin"

	feedLinks  = "https://feeds.example.com/"
	openFeed   = "open"
	closedFeed = "closed"
	// ownFeed belongs to the account of the bot.
	ownFeed = "ours"

	getCode      = "!connect"
	confirmTwin  = "!connect confirm"
	connections  = "!connections"
	announcement = "!announce The final is on Friday"
)

var connectionCode = regexp.MustCompile("!connect ([A-Z2-7]{8})`")

// town is a service whose communities each have announcements of their own.
type town struct {
	*fake.Server
}

func newsOf(community messaging.Address) messaging.Address { return "news-of-" + community }

func (town) FindAnnouncements(_ context.Context, community messaging.Address) (messaging.Entity, error) {
	if community == rival {
		return messaging.Entity{}, messaging.Deny("Only admins write announcements here.")
	}

	return messaging.Entity{Address: newsOf(community), Name: "news", Mention: "#news"}, nil
}

// FindMember finds whoever writes from a phone. The members of fake.Server are
// those of a community on the other service.
func (s town) FindMember(ctx context.Context, community messaging.Address, ref string) (messaging.Entity, error) {
	if strings.HasSuffix(ref, "@phone") {
		return messaging.Entity{Address: messaging.Address(ref), Name: ref, Mention: "@" + ref}, nil
	}

	return s.Server.FindMember(ctx, community, ref) //nolint:wrapcheck // the user reads it.
}

// Authorize also lets admin manage a community. The bot does not belong to admin.
func (s town) Authorize(
	ctx context.Context, community, actor messaging.Address, action messaging.Action, target messaging.Address,
) error {
	if actor == admin {
		actor = fake.Owner
	}

	return s.Server.Authorize(ctx, community, actor, action, target) //nolint:wrapcheck // the user reads it.
}

func feedAddress(name string) messaging.Address { return newsOf(messaging.Address(name + "@phone")) }

// townWithFeeds is a town whose service also has public feeds.
type townWithFeeds struct {
	town
}

func (townWithFeeds) FindBroadcast(_ context.Context, link string) (messaging.Broadcast, error) {
	name, found := strings.CutPrefix(link, feedLinks)
	if !found {
		return messaging.Broadcast{}, messaging.Refuse("That is not the link of a feed.")
	}

	return messaging.Broadcast{
		Entity: messaging.Entity{Address: feedAddress(name), Name: name, Mention: "the channel " + name},
		Own:    name == ownFeed,
	}, nil
}

// Publish fails for a feed that stopped letting the bot write after it was
// connected.
func (s townWithFeeds) Publish(ctx context.Context, recipient messaging.Address, text string) error {
	if recipient == feedAddress(closedFeed) {
		return messaging.Refuse("I am no longer an admin of that channel.")
	}

	_, err := s.SendText(ctx, recipient, text)

	return err //nolint:wrapcheck // the user reads it.
}

// towns is the bot running on two services with communities at once.
type towns struct {
	*pair

	transport messaging.Transport
}

func openTowns(t *testing.T) *towns {
	t.Helper()

	server, phone := fake.NewServer(), fake.NewServer()
	onPhone := func(addr messaging.Address) bool { return strings.HasSuffix(string(addr), "@phone") }
	joined := hub.New(slog.New(slog.DiscardHandler),
		hub.Link{Name: "Server", Transport: town{server}, Owns: func(addr messaging.Address) bool { return !onPhone(addr) }},
		hub.Link{Name: "Phone", Transport: townWithFeeds{town{phone}}, Owns: onPhone},
	)

	chat := run(t, server, &tracked{Hub: joined, work: server.Client}, nil, nil)

	err := phone.WaitConnected(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return &towns{pair: &pair{room: chat, phone: phone.Client}, transport: joined}
}

func (p *towns) client(community messaging.Address) *fake.Client {
	if strings.HasSuffix(string(community), "@phone") {
		return p.phone
	}

	return p.Client
}

// from returns the answer to text that from writes in community, which is a
// group of its own.
func (p *towns) from(t *testing.T, from, community messaging.Address, text string) answer {
	t.Helper()

	return p.tell(t, p.client(community), messaging.Message{
		Sender: from, Chat: community, Community: community, Group: true, Text: text,
	})
}

func (p *towns) owner(t *testing.T, community messaging.Address, text string) answer {
	t.Helper()

	return p.from(t, fake.Owner, community, text)
}

// asks returns the code that community gets.
func (p *towns) asks(t *testing.T, community messaging.Address) string {
	t.Helper()

	return codeFrom(t, p.owner(t, community, getCode))
}

func codeFrom(t *testing.T, got answer) string {
	t.Helper()

	found := connectionCode.FindStringSubmatch(got.text())
	if found == nil {
		t.Fatalf("%s got %+v, want a code", getCode, got)
	}

	return found[1]
}

func (p *towns) connect(t *testing.T, first, second messaging.Address) {
	t.Helper()

	p.owner(t, second, "!connect "+p.asks(t, first))
	wantText(t, "confirm", p.owner(t, first, confirmTwin), "now connected to "+string(second))
}

// announces returns where the announcement of community arrived, with its text,
// and the bot's answer.
func (p *towns) announces(t *testing.T, community messaging.Address) (map[messaging.Address]string, answer) {
	t.Helper()

	onServer, onPhone := len(p.Sent()), len(p.phone.Sent())
	got := p.owner(t, community, announcement)
	arrived := map[messaging.Address]string{}

	for _, sent := range append(p.Sent()[onServer:], p.phone.Sent()[onPhone:]...) {
		if strings.HasPrefix(string(sent.To), "news-of-") {
			arrived[sent.To] += sent.Text
		}
	}

	return arrived, got
}

func (p *towns) wantNews(t *testing.T, community messaging.Address, others ...messaging.Address) {
	t.Helper()

	arrived, _ := p.announces(t, community)
	if got := arrived[newsOf(community)]; got != "The final is on Friday" {
		t.Errorf("%s announced %q at home, want only the text", community, got)
	}

	for _, other := range others {
		if got, want := arrived[newsOf(other)], "News from "+string(community)+":\nThe final is on Friday"; got != want {
			t.Errorf("the announcement of %s reached %s as %q, want %q", community, other, got, want)
		}
	}

	if len(arrived) != len(others)+1 {
		t.Errorf("the announcement of %s arrived at %v, want only it and %v", community, arrived, others)
	}
}

func TestConnectedCommunitiesOnTwoServicesAnnounceInBothUntilEitherEndsIt(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	issued := chat.asks(t, fake.Community)

	before := len(chat.Sent())
	wantText(t, "the code", chat.owner(t, club, "!connect "+strings.ToLower(issued)), "asked community to confirm")

	asked := chat.Sent()[before:]
	if len(asked) != 1 || asked[0].To != fake.Community || !strings.Contains(asked[0].Text, string(club)) {
		t.Fatalf("the side that asked for the code was told %+v, want %s named there", asked, club)
	}

	chat.wantNews(t, fake.Community)
	chat.wantNews(t, club)

	before = len(chat.phone.Sent())

	chat.owner(t, fake.Community, confirmTwin)

	if told := chat.phone.Sent()[before:]; len(told) != 1 || told[0].To != club {
		t.Errorf("the other side was told %+v, want one notice", told)
	}

	chat.wantNews(t, fake.Community, club)
	chat.wantNews(t, club, fake.Community)

	wantText(t, "connections", chat.owner(t, club, connections), "1. "+string(fake.Community)+"\n")

	before = len(chat.Sent())

	chat.owner(t, club, "!disconnect 1")

	if told := chat.Sent()[before:]; len(told) != 1 || !strings.Contains(told[0].Text, "club@phone ended") {
		t.Errorf("the other side was told %+v, want that %s ended it", told, club)
	}

	chat.wantNews(t, fake.Community)
	chat.wantNews(t, club)
}

func TestOnlyThoseWhoManageACommunityConnectItOrAnnounce(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	issued := chat.asks(t, fake.Community)

	chat.owner(t, rival, "!connect "+issued)

	for _, text := range []string{getCode, "!connect " + issued, confirmTwin, connections, "!disconnect 1", announcement} {
		got := chat.from(t, fake.Ana, fake.Community, text)
		if got.reaction != refused && got.reaction != failed {
			t.Errorf("%q by a member got %+v, want it refused", text, got)
		}

		wantText(t, text, got, noPermission)
	}
}

func TestNothingIsConnectedWithoutAValidCode(t *testing.T) {
	t.Parallel()

	for name, attempt := range map[string]func(t *testing.T, chat *towns) answer{
		"a made-up code": func(t *testing.T, chat *towns) answer {
			t.Helper()
			chat.asks(t, fake.Community)

			return chat.owner(t, club, "!connect AAAAAAAA")
		},
		"a replaced code": func(t *testing.T, chat *towns) answer {
			t.Helper()

			old := chat.asks(t, fake.Community)
			chat.asks(t, fake.Community)

			return chat.owner(t, club, "!connect "+old)
		},
		"an expired code": func(t *testing.T, chat *towns) answer {
			t.Helper()

			issued := codeFrom(t, chat.tell(t, chat.Client, messaging.Message{
				Sender: fake.Owner, Chat: fake.Community, Community: fake.Community, Group: true,
				Text: getCode, Time: time.Now().Add(-time.Hour),
			}))

			return chat.owner(t, club, "!connect "+issued)
		},
		"their own code": func(t *testing.T, chat *towns) answer {
			t.Helper()

			return chat.owner(t, fake.Community, "!connect "+chat.asks(t, fake.Community))
		},
		"a claim on a code that was replaced": func(t *testing.T, chat *towns) answer {
			t.Helper()
			chat.owner(t, club, "!connect "+chat.asks(t, fake.Community))
			chat.asks(t, fake.Community)

			return chat.owner(t, fake.Community, confirmTwin)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat := openTowns(t)

			if got := attempt(t, chat); got.reaction != refused && got.reaction != failed {
				t.Errorf("got %+v, want it refused", got)
			}

			chat.owner(t, fake.Community, confirmTwin)
			chat.wantNews(t, fake.Community)
			chat.wantNews(t, club)
		})
	}
}

// The side that asked was told about the first community, so a second one that
// writes the same code must not take its place before the confirmation.
func TestACodeConnectsOnlyTheCommunityThatWroteItFirst(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	issued := chat.asks(t, fake.Community)

	chat.owner(t, club, "!connect "+issued)
	wantText(t, "the code again", chat.owner(t, rival, "!connect "+issued), "used")

	chat.owner(t, fake.Community, confirmTwin)
	chat.wantNews(t, fake.Community, club)
}

func TestAConnectionDoesNotReachTheOtherSidesConnections(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, fake.Community, club)
	chat.connect(t, club, another)

	chat.wantNews(t, fake.Community, club)
	chat.wantNews(t, another, club)
	chat.wantNews(t, club, fake.Community, another)
}

func TestAnAnnouncementNamesTheCommunitiesItDidNotReach(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, fake.Community, rival)
	chat.connect(t, fake.Community, another)

	arrived, got := chat.announces(t, fake.Community)
	wantText(t, "announce", got, "posted it here", "rival@phone: Only admins write announcements here.")

	if arrived[newsOf(another)] == "" || strings.Contains(got.text(), string(another)) {
		t.Errorf("the announcement arrived at %v and the answer was %+v, want %s reached", arrived, got, another)
	}

	// What cannot be posted at home is posted nowhere.
	arrived, _ = chat.announces(t, rival)
	if len(arrived) != 0 {
		t.Errorf("the refused announcement still arrived at %v", arrived)
	}
}

func TestAGroupThatJoinsACommunityLosesItsConnections(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, fake.Community, club)

	const whole messaging.Address = "whole@phone"

	inWhole := func(text string) answer {
		return chat.tell(t, chat.phone, messaging.Message{
			Sender: fake.Owner, Chat: club, Community: whole, Group: true, Text: text,
		})
	}

	wantText(t, "connections of the community", inWhole(connections), "connected to nothing")
	chat.wantNews(t, fake.Community)
}
