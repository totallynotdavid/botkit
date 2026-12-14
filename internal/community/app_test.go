package community_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/community"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/ratelimit"
	"github.com/totallynotdavid/botkit/internal/speech"
	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	done    = "✅"
	failed  = "❌"
	refused = "🚫"

	// noPermission is in the reply to a member who may not use a command.
	noPermission = "permission"
)

var errService = errors.New("the service is down")

// room is the bot running in a made-up server.
type room struct {
	*fake.Server

	jobs []cli.Job
}

func open(t *testing.T) *room {
	t.Helper()

	return openLimited(t, nil)
}

func openLimited(t *testing.T, limiter *ratelimit.Limiter) *room {
	t.Helper()

	server := fake.NewServer()

	return run(t, server, server, limiter, nil)
}

// openGroup is open on a service without roles, channels or timeouts.
func openGroup(t *testing.T) *room {
	t.Helper()

	server := fake.NewServer()

	return run(t, server, server.Group(), nil, nil)
}

// run starts the bot on transport, which is how it reaches server. A nil hears
// is a bot without a transcription server.
func run(
	t *testing.T, server *fake.Server, transport messaging.Transport, limiter *ratelimit.Limiter, hears *speech.Client,
) *room {
	t.Helper()

	return runOn(t, newDatabase(t), server, transport, limiter, hears)
}

func newDatabase(t *testing.T) *sql.DB {
	t.Helper()

	database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "community.db"), sqlite.WithoutSync())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		closeErr := database.Close()
		if closeErr != nil {
			t.Errorf("close database: %v", closeErr)
		}
	})

	return database
}

func runOn(
	t *testing.T, database *sql.DB, server *fake.Server, transport messaging.Transport, limiter *ratelimit.Limiter,
	hears *speech.Client,
) *room {
	t.Helper()

	return runWithSpeech(t, database, server, transport, limiter, hears, nil)
}

func runTTS(t *testing.T, server *fake.Server, tts *speech.TTSClient) *room {
	t.Helper()

	return runWithSpeech(t, newDatabase(t), server, server, nil, nil, tts)
}

func runWithSpeech(
	t *testing.T, database *sql.DB, server *fake.Server, transport messaging.Transport, limiter *ratelimit.Limiter,
	hears *speech.Client, tts *speech.TTSClient,
) *room {
	t.Helper()

	jobs := startBotWithSpeech(t, database, transport, limiter, hears, tts)

	err := server.WaitConnected(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return &room{Server: server, jobs: jobs}
}

// startBot runs the bot on transport until the test ends.
func startBot(
	t *testing.T, database *sql.DB, transport messaging.Transport, limiter *ratelimit.Limiter, hears *speech.Client,
) []cli.Job {
	t.Helper()

	return startBotWithSpeech(t, database, transport, limiter, hears, nil)
}

func startBotWithSpeech(
	t *testing.T, database *sql.DB, transport messaging.Transport, limiter *ratelimit.Limiter,
	hears *speech.Client, tts *speech.TTSClient,
) []cli.Job {
	t.Helper()

	log := slog.New(slog.DiscardHandler)

	host := module.Host{
		Database: database, Log: log, Prefix: "!", Speech: hears, TTS: tts,
		Owns: func(_ context.Context, user messaging.Address) (bool, error) { return user == fake.Owner, nil },
	}

	built, err := module.Build(t.Context(), host, community.Bot().Modules...)
	if err != nil {
		t.Fatal(err)
	}

	runtime := bot.New(transport, built.App, log, bot.Options{Groups: true, Limiter: limiter})
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)

	go func() { stopped <- runtime.Run(ctx) }()

	t.Cleanup(func() {
		stop()

		runErr := <-stopped
		if !errors.Is(runErr, context.Canceled) {
			t.Errorf("Run() = %v, want context canceled", runErr)
		}
	})

	return built.Jobs
}

// answer is what the bot did about one message.
type answer struct {
	replies  []fake.Sent
	reaction string
}

// says posts text in #general and returns the answer once the bot is done.
func (r *room) says(t *testing.T, from messaging.Address, text string) answer {
	t.Helper()

	return r.saysAt(t, from, text, time.Now())
}

func (r *room) saysAt(t *testing.T, from messaging.Address, text string, when time.Time) answer {
	t.Helper()

	return r.delivers(t, messaging.Message{
		Chat: fake.General, Sender: from, PushName: string(from), Group: true, Community: fake.Community,
		Text: text, Time: when,
	})
}

func (r *room) delivers(t *testing.T, msg messaging.Message) answer {
	t.Helper()

	before := len(r.Sent())
	msg = r.Deliver(msg)
	r.settle(t)

	got := answer{replies: r.Sent()[before:]}

	for _, reaction := range r.Reactions() {
		if reaction.MessageID == msg.ID {
			got.reaction = reaction.Emoji
		}
	}

	return got
}

// set runs a command of the owner that must succeed.
func (r *room) set(t *testing.T, text string) {
	t.Helper()

	got := r.says(t, fake.Owner, text)
	if got.reaction != done {
		t.Fatalf("%q got %+v, want %s", text, got, done)
	}
}

func (r *room) settle(t *testing.T) {
	t.Helper()

	err := r.WaitForWork(t.Context())
	if err != nil {
		t.Fatal(err)
	}
}

func TestANewMemberIsGreetedAndGetsTheAutomaticRole(t *testing.T) {
	t.Parallel()

	chat := open(t)
	chat.set(t, "!welcome set Hi {user}, read the rules")
	chat.set(t, "!autorole @gamers")

	chat.Join("rosa")
	chat.settle(t)
	chat.set(t, "!welcome channel #announcements")
	chat.Join("pedro")
	chat.settle(t)

	want := []fake.Sent{
		{To: fake.General, Text: "Hi @rosa, read the rules"},
		{To: fake.Announcements, Text: "Hi @pedro, read the rules"},
	}
	for _, greeting := range want {
		if !slices.ContainsFunc(chat.Sent(), func(sent fake.Sent) bool {
			return sent.To == greeting.To && sent.Text == greeting.Text
		}) {
			t.Errorf("sent %+v, want %+v among them", chat.Sent(), greeting)
		}
	}

	if roles := chat.Members()["rosa"].Roles; !slices.Equal(roles, []messaging.Address{fake.Gamers}) {
		t.Errorf("rosa has roles %v, want %v", roles, fake.Gamers)
	}
}

func TestANewMemberIsLeftAloneByDefault(t *testing.T) {
	t.Parallel()

	chat := open(t)
	chat.Join("rosa")
	chat.settle(t)

	if sent := chat.Sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want nothing", sent)
	}
}

func TestChatterIsNotAnsweredAndNotCounted(t *testing.T) {
	t.Parallel()

	limiter, err := ratelimit.NewLimiter(1, time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	chat := openLimited(t, limiter)

	for _, text := range []string{"good morning", "!!!", "!nosuchcommand", "wow!"} {
		got := chat.says(t, fake.Ana, text)
		if len(got.replies) != 0 || got.reaction != "" {
			t.Errorf("%q got %+v, want no answer", text, got)
		}
	}

	if got := chat.says(t, fake.Ana, "!warnings"); len(got.replies) != 1 {
		t.Errorf("the first command got %+v, want one reply", got)
	}
}

func TestMembersPickOnlyTheRolesOnOffer(t *testing.T) {
	t.Parallel()

	chat := open(t)

	if got := chat.says(t, fake.Ana, "!join gamers"); got.reaction != failed {
		t.Errorf("join before the role is on offer got %+v, want %s", got, failed)
	}

	chat.set(t, "!roles add @gamers")

	if got := chat.says(t, fake.Ana, "!join gamers"); got.reaction != done {
		t.Errorf("join got %+v, want %s", got, done)
	}

	if roles := chat.Members()[fake.Ana].Roles; !slices.Equal(roles, []messaging.Address{fake.Gamers}) {
		t.Errorf("ana has roles %v, want %v", roles, fake.Gamers)
	}

	if got := chat.says(t, fake.Ana, "!leave gamers"); got.reaction != done {
		t.Errorf("leave got %+v, want %s", got, done)
	}

	if roles := chat.Members()[fake.Ana].Roles; len(roles) != 0 {
		t.Errorf("ana still has roles %v", roles)
	}
}

func TestModerationActsOnTheMemberAndIsLogged(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC)
	chat := open(t)
	chat.set(t, "!modlog #mod-log")

	steps := []struct {
		command string
		log     string
		check   func(members map[messaging.Address]fake.Member) bool
	}{
		{
			command: "!warn @luis Keep it civil", log: "owner warned luis: Keep it civil",
			check: func(members map[messaging.Address]fake.Member) bool { return members[fake.Luis].Muted.IsZero() },
		},
		{
			command: "!timeout @luis 2d Spam", log: "owner timed out luis for 2d: Spam",
			check: func(members map[messaging.Address]fake.Member) bool {
				return members[fake.Luis].Muted.Equal(now.Add(48 * time.Hour))
			},
		},
		{
			command: "!timeout @luis off", log: "owner lifted the timeout of luis",
			check: func(members map[messaging.Address]fake.Member) bool { return members[fake.Luis].Muted.IsZero() },
		},
		{
			command: "!kick @luis Enough", log: "owner kicked luis: Enough",
			check: func(members map[messaging.Address]fake.Member) bool {
				_, here := members[fake.Luis]

				return !here
			},
		},
	}

	// The steps share one member, so they run in order.
	for _, step := range steps {
		got := chat.saysAt(t, fake.Owner, step.command, now)
		if got.reaction != done {
			t.Fatalf("%q got %+v, want %s", step.command, got, done)
		}

		last := got.replies[len(got.replies)-1]
		if last.To != fake.ModLog || last.Text != step.log {
			t.Errorf("%q logged %+v, want %q", step.command, last, step.log)
		}

		if !step.check(chat.Members()) {
			t.Errorf("after %q the members are %+v", step.command, chat.Members())
		}
	}
}

func TestAGroupGetsWhatItsServiceHas(t *testing.T) {
	t.Parallel()

	chat := openGroup(t)
	chat.set(t, "!welcome set Hi {user}")
	chat.set(t, "!welcome channel here")
	chat.set(t, "!modlog here")
	chat.set(t, "!warn @luis Spam")
	chat.set(t, "!kick @luis Spam")

	if _, stayed := chat.Members()[fake.Luis]; stayed {
		t.Error("luis is still in the group")
	}

	chat.Join("rosa")
	chat.settle(t)

	want := []fake.Sent{
		{To: fake.General, Text: "@luis, this is warning 1: Spam"},
		{To: fake.General, Text: "owner warned luis: Spam"},
		{To: fake.General, Text: "owner kicked luis: Spam"},
		{To: fake.General, Text: "Hi @rosa"},
	}
	if sent := chat.Sent(); !slices.Equal(sent, want) {
		t.Errorf("sent %+v, want %+v", sent, want)
	}

	const (
		noRoles = "no roles"
		noGroup = "can't find"
	)

	for command, reason := range map[string]string{
		"!timeout @ana 10m":    "time out",
		"!roles":               noRoles,
		"!join gamers":         noRoles,
		"!autorole @gamers":    noRoles,
		"!welcome channel any": noGroup,
		// What these two write is about members, so it never goes to a public feed.
		"!modlog " + fake.NewsLink:          noGroup,
		"!welcome channel " + fake.NewsLink: noGroup,
	} {
		got := chat.says(t, fake.Owner, command)
		if got.reaction != failed || len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, reason) {
			t.Errorf("%q got %+v, want %s and %q", command, got, failed, reason)
		}
	}
}

func TestRequestsThatCannotBeDoneAreRefusedWithAReason(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		from     messaging.Address
		command  string
		reaction string
		reply    string
	}{
		"a member moderates":            {fake.Ana, "!kick @luis", refused, noPermission},
		"a member configures":           {fake.Ana, "!welcome set hi", refused, noPermission},
		"a member reads another's file": {fake.Ana, "!warnings @luis", refused, noPermission},
		"the owner is the target":       {fake.Owner, "!kick @owner", refused, "owner"},
		"a role above the bot's":        {fake.Owner, "!roles add @staff", refused, "above"},
		"an unknown member":             {fake.Owner, "!warn @nobody hi", failed, "@nobody"},
		"a warning with no reason":      {fake.Owner, "!warn @luis", failed, "!help warn"},
		"a timeout over 28 days":        {fake.Owner, "!timeout @luis 29d", failed, "28 days"},
		"a time that does not exist":    {fake.Owner, "!post daily 25:00 #general hi", failed, "25:00"},
		"a day that does not exist":     {fake.Owner, "!post weekly someday 09:00 #general hi", failed, "someday"},
		"the clock of the host":         {fake.Owner, "!timezone Local", failed, "Local"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat := open(t)

			got := chat.says(t, test.from, test.command)
			if got.reaction != test.reaction {
				t.Errorf("reaction = %q, want %q", got.reaction, test.reaction)
			}

			if len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, test.reply) {
				t.Errorf("replies = %+v, want one with %q", got.replies, test.reply)
			}

			if len(chat.Members()) != 3 {
				t.Errorf("members = %+v, want nobody removed", chat.Members())
			}
		})
	}
}
