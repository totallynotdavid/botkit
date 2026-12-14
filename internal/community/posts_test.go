package community_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

// planned is 08:00 on a Monday in Lima, which is five hours behind UTC.
func planned() time.Time { return time.Date(2026, time.March, 2, 13, 0, 0, 0, time.UTC) }

// due runs the bot's jobs at when and returns what they sent.
func (r *room) due(t *testing.T, when time.Time) ([]fake.Sent, error) {
	t.Helper()

	before := len(r.Sent())

	var err error
	for _, job := range r.jobs {
		err = errors.Join(err, job.Run(t.Context(), r.Server, when))
	}

	return r.Sent()[before:], err
}

func openWithPost(t *testing.T, plan string) *room {
	t.Helper()

	chat := open(t)
	chat.set(t, "!timezone America/Lima")

	got := chat.saysAt(t, fake.Owner, "!post "+plan+" #announcements Game night", planned())
	if got.reaction != done {
		t.Fatalf("post got %+v, want %s", got, done)
	}

	return chat
}

// sends checks how many posts go out at when, and that each is the planned one.
func (r *room) sends(t *testing.T, when time.Time, want int) {
	t.Helper()

	sent, err := r.due(t, when)
	if err != nil {
		t.Fatal(err)
	}

	if len(sent) != want {
		t.Errorf("at %s sent %+v, want %d posts", when, sent, want)
	}

	for _, post := range sent {
		if post.To != fake.Announcements || post.Text != "Game night" {
			t.Errorf("sent %+v, want the post in #announcements", post)
		}
	}
}

func TestAPostIsSentOnceEachTimeItIsDue(t *testing.T) {
	t.Parallel()

	nine := planned().Add(time.Hour)
	week := 7 * 24 * time.Hour

	tests := map[string]struct {
		plan  string
		first time.Time
		again time.Time
	}{
		"daily, later today":         {"daily 09:00", nine, nine.AddDate(0, 0, 1)},
		"daily, already past today":  {"daily 07:00", nine.Add(22 * time.Hour), nine.Add(46 * time.Hour)},
		"weekly, later today":        {"weekly mon 09:00", nine, nine.Add(week)},
		"weekly, already past today": {"weekly monday 07:00", nine.Add(week - 2*time.Hour), nine.Add(2*week - 2*time.Hour)},
		"weekly, another day":        {"weekly sun 09:00", nine.AddDate(0, 0, 6), nine.AddDate(0, 0, 13)},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat := openWithPost(t, test.plan)

			chat.sends(t, test.first.Add(-time.Minute), 0)
			chat.sends(t, test.first, 1)
			chat.sends(t, test.first.Add(time.Minute), 0)
			chat.sends(t, test.again.Add(-time.Minute), 0)
			chat.sends(t, test.again, 1)
		})
	}
}

func TestAPostForTheAnnouncementsGoesThereOnEveryService(t *testing.T) {
	t.Parallel()

	for name, start := range map[string]func(*testing.T) *room{"channels": open, "groups": openGroup} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat := start(t)
			chat.set(t, "!timezone America/Lima")

			got := chat.saysAt(t, fake.Owner, "!post daily 09:00 announcements Game night", planned())
			if got.reaction != done {
				t.Fatalf("post got %+v, want %s", got, done)
			}

			chat.sends(t, planned().Add(time.Hour), 1)
		})
	}
}

func TestAPostGoesToTheFeedItsLinkNames(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)

	got := chat.saysAt(t, fake.Owner, "!post daily 14:00 "+fake.NewsLink+" Game night", planned())
	if got.reaction != done {
		t.Fatalf("post got %+v, want %s", got, done)
	}

	sent, err := chat.due(t, planned().Add(time.Hour))
	if want := []fake.Sent{{To: fake.News, Text: "Game night"}}; err != nil || !slices.Equal(sent, want) {
		t.Errorf("sent %+v, %v, want %+v", sent, err, want)
	}
}

func TestALinkTheBotMayNotPostToIsRefused(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		start  func(*testing.T) *room
		from   messaging.Address
		link   string
		reason string
	}{
		"not allowed":              {openGroup, fake.Owner, "https://example.com/channel/other", "may not post"},
		"a service without feeds":  {open, fake.Owner, fake.NewsLink, "cannot post to a link"},
		"a member without a right": {openGroup, fake.Ana, fake.NewsLink, noPermission},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := test.start(t).says(t, test.from, "!post daily 14:00 "+test.link+" Game night")
			if len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, test.reason) {
				t.Errorf("post got %+v, want a refusal with %q", got, test.reason)
			}
		})
	}
}

func TestAPostThatFailedIsTriedAgainUntilItIsTooLate(t *testing.T) {
	t.Parallel()

	nine := planned().Add(time.Hour)

	tests := map[string]struct {
		retry time.Time
		want  int
	}{
		"soon after": {nine.Add(5 * time.Minute), 1},
		"too late":   {nine.Add(time.Hour), 0},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat := openWithPost(t, "daily 09:00")

			chat.FailSends(errService)

			_, err := chat.due(t, nine)
			if !errors.Is(err, errService) {
				t.Fatalf("the job returned %v, want %v", err, errService)
			}

			chat.FailSends(nil)

			sent, err := chat.due(t, test.retry)
			if err != nil || len(sent) != test.want {
				t.Errorf("the retry sent %+v, %v, want %d posts", sent, err, test.want)
			}

			sent, err = chat.due(t, nine.AddDate(0, 0, 1))
			if err != nil || len(sent) != 1 {
				t.Errorf("the next day sent %+v, %v, want one post", sent, err)
			}
		})
	}
}

func TestTheListSaysWhereEachPostGoes(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	chat.set(t, "!post daily 09:00 here Standup")
	chat.set(t, "!post daily 10:00 announcements Game night")
	chat.set(t, "!post daily 11:00 "+fake.NewsLink+" Release")

	chat.wantIn(t, fake.General, fake.Community, "!posts",
		"1. daily 09:00 to this chat,", "2. daily 10:00 to #announcements,",
		"3. daily 11:00 to the channel "+string(fake.News)+",")
	chat.wantIn(t, fake.Announcements, fake.Community, "!posts",
		"1. daily 09:00 to another chat,", "2. daily 10:00 to this chat,")
}

func TestPostsOfTheFirstReleaseAreKept(t *testing.T) {
	t.Parallel()

	database := newDatabase(t)

	// The table of v0.0.1, with a post due an hour after planned.
	_, err := database.ExecContext(t.Context(), `
		CREATE TABLE posts (
		    id INTEGER PRIMARY KEY AUTOINCREMENT,
		    community TEXT NOT NULL,
		    channel TEXT NOT NULL,
		    schedule TEXT NOT NULL,
		    text TEXT NOT NULL,
		    author TEXT NOT NULL,
		    next_at INTEGER NOT NULL
		);
		INSERT INTO posts (community, channel, schedule, text, author, next_at)
		VALUES (?, ?, 'daily 14:00', 'Game night', ?, ?)`,
		fake.Community, fake.Announcements, fake.Owner, planned().Add(time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}

	server := fake.NewServer()
	chat := runOn(t, database, server, server, nil, nil)

	chat.wantIn(t, fake.General, fake.Community, "!posts", "1. daily 14:00 to another chat,")
	chat.sends(t, planned().Add(time.Hour), 1)
}

func TestPostsFollowANewTimezone(t *testing.T) {
	t.Parallel()

	chat := openWithPost(t, "daily 09:00")

	// 09:00 in Madrid on the next day is 08:00 UTC.
	got := chat.saysAt(t, fake.Owner, "!timezone Europe/Madrid", planned())
	if got.reaction != done {
		t.Fatalf("timezone got %+v, want %s", got, done)
	}

	sent, err := chat.due(t, planned().Add(time.Hour))
	if err != nil || len(sent) != 0 {
		t.Errorf("at 09:00 in Lima sent %+v, %v, want nothing", sent, err)
	}

	sent, err = chat.due(t, planned().Add(19*time.Hour))
	if err != nil || len(sent) != 1 {
		t.Errorf("at 09:00 in Madrid sent %+v, %v, want one post", sent, err)
	}
}

func TestARemovedPostIsNotSent(t *testing.T) {
	t.Parallel()

	chat := openWithPost(t, "daily 09:00")
	chat.set(t, "!unpost 1")

	sent, err := chat.due(t, planned().Add(time.Hour))
	if err != nil || len(sent) != 0 {
		t.Errorf("sent %+v, %v, want nothing", sent, err)
	}
}
