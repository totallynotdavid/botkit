package community_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	coming   = "!events"
	noEvents = "no events coming"
)

var (
	errOffline = errors.New("the service is offline")

	eventNumber = regexp.MustCompile(`Event (\d+) is on`)
)

// gameNight is when the event of plans starts: 19:00 in Lima on the Friday after
// planned.
func gameNight() time.Time { return time.Date(2026, time.March, 7, 0, 0, 0, 0, time.UTC) }

func (p *towns) at(t *testing.T, when time.Time, from, community messaging.Address, text string) answer {
	t.Helper()

	return p.tell(t, p.client(community), messaging.Message{
		Sender: from, Chat: community, Community: community, Group: true, Text: text, Time: when,
	})
}

// plans makes an event in community and returns its number.
func (p *towns) plans(t *testing.T, community messaging.Address) string {
	t.Helper()

	p.owner(t, community, "!timezone America/Lima")

	got := p.at(t, planned(), fake.Owner, community, "!event fri 19:00 Game night")

	found := eventNumber.FindStringSubmatch(got.text())
	if found == nil {
		t.Fatalf("!event got %+v, want its number", got)
	}

	return found[1]
}

func (p *towns) answers(t *testing.T, from, community messaging.Address, text string) {
	t.Helper()

	got := p.at(t, planned(), from, community, text)
	if got.reaction != done {
		t.Errorf("%q of %s in %s got %+v, want %s", text, from, community, got, done)
	}
}

func (p *towns) wantEvents(t *testing.T, community messaging.Address, parts ...string) {
	t.Helper()

	wantText(t, "events in "+string(community), p.at(t, planned(), fake.Ana, community, coming), parts...)
}

// reminds runs the bot's jobs at when and returns what each chat was sent.
func (p *towns) reminds(t *testing.T, when time.Time) (map[messaging.Address]string, error) {
	t.Helper()

	onServer, onPhone := len(p.Sent()), len(p.phone.Sent())

	var err error
	for _, job := range p.jobs {
		err = errors.Join(err, job.Run(t.Context(), p.transport, when))
	}

	told := map[messaging.Address]string{}
	for _, sent := range append(p.Sent()[onServer:], p.phone.Sent()[onPhone:]...) {
		told[sent.To] += sent.Text
	}

	return told, err
}

// wantReminders checks that the jobs at when write to the chats of want only,
// and that each text there has the given part.
func (p *towns) wantReminders(t *testing.T, when time.Time, want map[messaging.Address]string) {
	t.Helper()

	told, err := p.reminds(t, when)
	if err != nil {
		t.Fatal(err)
	}

	for chat, part := range want {
		if !strings.Contains(told[chat], part) {
			t.Errorf("at %s the bot told %s %q, want %q", when, chat, told[chat], part)
		}
	}

	if len(told) != len(want) {
		t.Errorf("at %s the bot wrote %v, want only %v", when, told, want)
	}
}

func TestAnEventGathersAnswersFromConnectedCommunitiesAndRemindsOnce(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, fake.Community, club)

	onPhone := len(chat.phone.Sent())
	number := chat.plans(t, fake.Community)

	invited := answer{replies: chat.phone.Sent()[onPhone:]}
	wantText(t, "the invitation", invited, "News from community:", "Game night",
		"Fri 2026-03-06 19:00 (America/Lima)", "!yes "+number)

	chat.answers(t, fake.Ana, fake.Community, "!yes")
	chat.answers(t, evePhone, club, "!yes "+number)
	chat.answers(t, anaPhone, club, "!no")

	chat.wantEvents(t, fake.Community, number+". Fri 2026-03-06 19:00 (America/Lima): Game night. 2 yes, 1 no")
	chat.wantEvents(t, club, "Game night, from community. 2 yes, 1 no")

	chat.wantReminders(t, gameNight().Add(-61*time.Minute), nil)
	chat.wantReminders(t, gameNight().Add(-time.Hour), map[messaging.Address]string{
		fake.Community: "starts in 60 minutes, on Fri 2026-03-06 19:00 (America/Lima).\n@" + string(fake.Ana),
		club:           "@" + string(evePhone),
	})
	chat.wantReminders(t, gameNight().Add(-59*time.Minute), nil)

	wantText(t, "events after the start",
		chat.at(t, gameNight().Add(time.Second), fake.Ana, fake.Community, coming), noEvents)
}

func TestAPersonWithLinkedAccountsCountsOnceWithTheirLastAnswer(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, fake.Community, club)
	chat.plans(t, fake.Community)

	chat.answers(t, fake.Ana, fake.Community, "!no")
	chat.answers(t, anaPhone, club, "!yes")
	chat.wantEvents(t, fake.Community, "1 yes, 1 no")

	chat.phones(t, anaPhone, "!link "+code(t, chat.ana(t, "!link")))
	chat.phones(t, anaPhone, confirm)
	chat.wantEvents(t, fake.Community, "1 yes, 0 no")

	chat.answers(t, fake.Ana, fake.Community, "!yes")
	chat.wantEvents(t, fake.Community, "1 yes, 0 no")

	chat.wantReminders(t, gameNight().Add(-time.Hour),
		map[messaging.Address]string{fake.Community: "@" + string(fake.Ana)})
}

func TestAReminderThatFailsIsSentAgainUntilTheEventIsUnderWay(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		back time.Duration
		want map[messaging.Address]string
	}{
		"back before the start": {-time.Minute, map[messaging.Address]string{fake.Community: "Game night starts in a minute."}},
		"back just after it":    {10 * time.Minute, map[messaging.Address]string{fake.Community: "Game night starts now."}},
		"back too late":         {16 * time.Minute, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat := openTowns(t)
			chat.plans(t, fake.Community)
			chat.answers(t, fake.Ana, fake.Community, "!yes")

			chat.FailSends(errOffline)

			_, err := chat.reminds(t, gameNight().Add(-time.Hour))
			if !errors.Is(err, errOffline) {
				t.Errorf("the failed reminder returned %v, want %v", err, errOffline)
			}

			chat.FailSends(nil)
			chat.wantReminders(t, gameNight().Add(test.back), test.want)
		})
	}
}

func TestWhoSaysYesAfterTheReminderIsNotReminded(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.plans(t, fake.Community)
	chat.at(t, gameNight().Add(-30*time.Minute), fake.Ana, fake.Community, "!yes")

	chat.wantReminders(t, gameNight().Add(-29*time.Minute), nil)
}

func TestAnEventAtShortNoticeRemindsAtTheStart(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.owner(t, fake.Community, "!timezone America/Lima")
	chat.at(t, planned(), fake.Owner, fake.Community, "!event today 08:30 Call")
	chat.answers(t, fake.Ana, fake.Community, "!yes")

	start := planned().Add(30 * time.Minute)
	chat.wantReminders(t, start.Add(-time.Minute), nil)
	chat.wantReminders(t, start, map[messaging.Address]string{fake.Community: "Call starts now."})
}

func TestOnlyTheCommunityThatPlannedAnEventCancelsIt(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, fake.Community, club)
	number := chat.plans(t, fake.Community)
	chat.answers(t, evePhone, club, "!yes")

	for who, got := range map[string]answer{
		"a member":            chat.at(t, planned(), fake.Ana, fake.Community, "!cancel "+number),
		"the other community": chat.at(t, planned(), fake.Owner, club, "!cancel "+number),
	} {
		if got.reaction != refused && got.reaction != failed {
			t.Errorf("a cancel by %s got %+v, want it refused", who, got)
		}
	}

	chat.wantEvents(t, club, "Game night")

	onPhone := len(chat.phone.Sent())
	wantText(t, "cancel", chat.at(t, planned(), fake.Owner, fake.Community, "!cancel "+number), "is cancelled")
	wantText(t, "the notice", answer{replies: chat.phone.Sent()[onPhone:]}, "Cancelled: Game night")

	chat.wantEvents(t, club, noEvents)
	chat.wantReminders(t, gameNight().Add(-time.Hour), nil)
}

func TestAnEventIsSeenOnlyWhileTheCommunitiesAreConnected(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, fake.Community, club)
	chat.plans(t, fake.Community)
	chat.wantEvents(t, another, noEvents)

	chat.owner(t, club, "!disconnect 1")
	chat.wantEvents(t, club, noEvents)
	chat.wantEvents(t, fake.Community, "Game night")
}

// Nobody can answer an event that was never announced.
func TestAnEventThatCannotBeAnnouncedIsNotKept(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.connect(t, rival, club)
	chat.owner(t, rival, "!timezone America/Lima")

	got := chat.at(t, planned(), fake.Owner, rival, "!event fri 19:00 Game night")
	wantText(t, "event", got, "Only admins write announcements here.")
	chat.wantEvents(t, rival, noEvents)
	chat.wantEvents(t, club, noEvents)

	// One that is announced at home stays, and names who did not hear of it.
	chat.owner(t, club, "!timezone America/Lima")

	got = chat.at(t, planned(), fake.Owner, club, "!event fri 19:00 Game night")
	wantText(t, "event", got, "I could not tell everyone", "rival@phone: Only admins write announcements here.")
	chat.wantEvents(t, rival, "Game night, from club@phone")
}

func TestAnAnswerNamesTheEventWhenThereAreSeveral(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	wantText(t, "yes", chat.at(t, planned(), fake.Ana, fake.Community, "!yes"), noEvents)

	first := chat.plans(t, fake.Community)
	chat.plans(t, fake.Community)

	wantText(t, "yes", chat.at(t, planned(), fake.Ana, fake.Community, "!yes"), "more than one event")
	wantText(t, "yes 99", chat.at(t, planned(), fake.Ana, fake.Community, "!yes 99"), "no event 99 here")
	chat.answers(t, fake.Ana, fake.Community, "!yes "+first)
	chat.wantEvents(t, fake.Community, "1 yes, 0 no", "0 yes, 0 no")
}

func TestAnEventTakesADayInTheTimezoneOfTheCommunity(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	// It is Monday 08:00 in Lima.
	event := func(args string) answer {
		return chat.at(t, planned(), fake.Owner, fake.Community, "!event "+args)
	}

	wantText(t, "an event without a timezone", event("fri 19:00 Game night"), "!timezone America/Lima")
	chat.owner(t, fake.Community, "!timezone America/Lima")

	for args, want := range map[string]string{
		"today 19:00 Game night":                   "Mon 2026-03-02 19:00",
		"tomorrow 07:00 Game night":                "Tue 2026-03-03 07:00",
		"Mon 19:00 Game night":                     "Mon 2026-03-02 19:00",
		"mon 07:00 Game night":                     "Mon 2026-03-09 07:00",
		"sunday 19:00 Game night":                  "Sun 2026-03-08 19:00",
		"2026-12-31 23:00 Game night":              "Thu 2026-12-31 23:00",
		"today 07:00 Game night":                   "That time has passed. It is Mon 2026-03-02 08:00 now",
		"2026-03-01 19:00 Game night":              "That time has passed",
		"someday 19:00 Game night":                 "don't know the day",
		"2026-02-30 19:00 Game night":              "don't know the day",
		"fri 7pm Game night":                       "can't read the time",
		"fri 19:00":                                "!help event",
		"fri 19:00 " + strings.Repeat("long", 400): "too long",
	} {
		wantText(t, args, event(args), want)
	}

	got := chat.at(t, planned(), fake.Ana, fake.Community, "!event fri 19:00 Game night")
	wantText(t, "an event by a member", got, noPermission)
}

func TestAGroupThatJoinsACommunityBringsItsEvents(t *testing.T) {
	t.Parallel()

	chat := openTowns(t)
	chat.plans(t, club)

	got := chat.tell(t, chat.phone, messaging.Message{
		Sender: evePhone, Chat: club, Community: "whole@phone", Group: true, Text: coming, Time: planned(),
	})
	wantText(t, "events in the community the group joined", got, "Game night")
}
