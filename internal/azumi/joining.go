package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	joiningFeature = "joining in"

	// lookBack is how much of a conversation the bot can join when the operator
	// switches a group on.
	lookBack = 2 * time.Hour
	// maxHeard is how many messages it reads at once.
	maxHeard = 120
	// maxSaying is in characters. keptSayings are for each chat, and more than the
	// most that the bot says in a day, because the limit of a day counts them.
	maxSaying   = 2000
	keptSayings = 20
)

// every is in minutes, and quiet_from and quiet_to are hours. upto is the number of
// the last message in the journal that the bot looked at. Times are Unix seconds, and 0
// is never. A saying is one time that the bot joined in.
const joiningSchema = `
CREATE TABLE IF NOT EXISTS azumi_joining (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    every INTEGER NOT NULL,
    fewest INTEGER NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    note TEXT NOT NULL,
    upto INTEGER NOT NULL,
    looked INTEGER NOT NULL DEFAULT 0,
    problem TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS azumi_sayings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS azumi_sayings_chat ON azumi_sayings (chat, id);
`

// joiner has the bot say something that nobody asked for, in the groups that the
// operator chose.
type joiner struct {
	database *sql.DB
	journal  *journal
	switches *module.Switches
	zone     *time.Location
	log      *slog.Logger
	// joinIn says something about what was heard, or nothing, and returns it.
	joinIn func(ctx context.Context, transport messaging.Transport, place messaging.Message, heard, note string) (string, error)
}

// joined is a group where the bot joins in.
type joined struct {
	unasked.Manners
	unasked.Seen

	chat    messaging.Address
	isOn    bool
	upto    int64
	problem string
}

func (j joiner) module() module.Module {
	return module.Module{
		Name: joiningFeature, About: "Says something without a tag now and then, in the groups that your operator chose.",
		Page: j.page(), Knows: j.known, OnDelete: deleteJoining,
		Jobs: []module.Job{{Name: "join in", Every: everyMinute, Run: j.run}},
	}
}

// reads reports whether the bot joins in chat.
func (j joiner) reads(ctx context.Context, chat messaging.Address) (bool, error) {
	if !j.switches.On(joiningFeature) {
		return false, nil
	}

	var joins bool

	err := j.database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM azumi_joining WHERE chat = ? AND is_on)`,
		chat).Scan(&joins)
	if err != nil {
		return false, fmt.Errorf("look whether the bot joins in: %w", err)
	}

	return joins, nil
}

func (j joiner) known(ctx context.Context, chat messaging.Address) (string, error) {
	joins, err := j.reads(ctx, chat)
	if err != nil || !joins {
		return "", err
	}

	return "In this chat you also say something without a tag now and then, because your operator chose that.", nil
}

// run joins in where it is time, one group after another.
func (j joiner) run(ctx context.Context, transport messaging.Transport, now time.Time) error {
	groups, err := j.query(ctx, `WHERE is_on ORDER BY looked, chat`)
	if err != nil {
		return err
	}

	for index := range groups {
		one := &groups[index]

		isDue, err := j.claim(ctx, one, now)
		if err != nil {
			return err
		}

		if !isDue {
			continue
		}

		err = j.look(ctx, transport, one, now)
		if err != nil {
			j.log.ErrorContext(ctx, "could not join in", "chat", one.chat, "error", err)

			err = j.failed(ctx, one.chat, err)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

// claim moves looked when the bot may join in, so that it waits before the next time
// whatever comes of this one.
func (j joiner) claim(ctx context.Context, one *joined, now time.Time) (bool, error) {
	err := j.see(ctx, one, now)
	if err != nil || one.Held(&one.Seen, now.In(j.zone)) != "" {
		return false, err
	}

	return module.Change(ctx, j.database, `UPDATE azumi_joining SET looked = ? WHERE chat = ? AND looked = ? AND is_on`,
		now.Unix(), one.chat, one.LookedAt.Unix())
}

// see fills in how the group stands at now.
func (j joiner) see(ctx context.Context, one *joined, now time.Time) error {
	count, newest, err := j.journal.amongThemselves(ctx, one.chat, one.upto)
	if err != nil {
		return err
	}

	here := now.In(j.zone)
	midnight := time.Date(here.Year(), here.Month(), here.Day(), 0, 0, 0, 0, j.zone)
	one.New, one.Newest, one.Day = count, newest, unasked.DayOf(here)

	err = j.database.QueryRowContext(ctx, `SELECT count(*) FROM azumi_sayings WHERE chat = ? AND at >= ?`,
		one.chat, midnight.Unix()).Scan(&one.Spoken)
	if err != nil {
		return fmt.Errorf("count what the bot said today: %w", err)
	}

	return nil
}

// look shows the model what people wrote to each other since the last time. After a
// failure the next look has it too.
func (j joiner) look(ctx context.Context, transport messaging.Transport, one *joined, now time.Time) error {
	err := j.journal.lookAtAfter(ctx, one.chat, one.upto, now)
	if err != nil {
		return err
	}

	written, err := j.journal.after(ctx, one.chat, one.upto, maxHeard)
	if err != nil || len(written) == 0 {
		return err
	}

	last := &written[len(written)-1]
	place := messaging.Message{
		Chat: one.chat, Community: last.community, Group: true, Time: now, Sender: one.chat, User: one.chat,
	}

	said, err := j.joinIn(ctx, transport, place, j.transcribe(written), one.Note)
	if err != nil {
		return err
	}

	return j.finish(ctx, one.chat, last.number, said, now)
}

// transcribe leaves out what people asked the bot, because it answered that.
func (j joiner) transcribe(written []entry) string {
	lines := make([]string, 0, len(written))

	for index := range written {
		one := &written[index]
		if !one.isForBot {
			lines = append(lines, one.line(one.at.In(j.zone).Format("15:04"), "picture"))
		}
	}

	return strings.Join(lines, "\n")
}

// finish keeps what the bot said, if anything. People have it by now, so a stopping bot
// still writes it down.
func (j joiner) finish(ctx context.Context, chat messaging.Address, upto int64, said string, now time.Time) error {
	ctx = context.WithoutCancel(ctx)

	_, err := module.Change(ctx, j.database, `UPDATE azumi_joining SET upto = ?, problem = '' WHERE chat = ?`, upto, chat)
	if err != nil || said == "" {
		return err
	}

	_, err = module.Change(ctx, j.database, `INSERT INTO azumi_sayings (chat, text, at) VALUES (?, ?, ?)`,
		chat, firstOf(said, maxSaying), now.Unix())
	if err != nil {
		return err
	}

	_, err = module.Change(ctx, j.database, `
DELETE FROM azumi_sayings WHERE chat = ?1 AND id NOT IN (
    SELECT id FROM azumi_sayings WHERE chat = ?1 ORDER BY id DESC LIMIT ?2
)`, chat, keptSayings)

	return err
}

func (j joiner) failed(ctx context.Context, chat messaging.Address, why error) error {
	_, err := module.Change(context.WithoutCancel(ctx), j.database, `UPDATE azumi_joining SET problem = ? WHERE chat = ?`,
		firstOf(why.Error(), maxProblem), chat)

	return err
}

func (j joiner) query(ctx context.Context, which string, args ...any) ([]joined, error) {
	return module.Read(ctx, j.database, func(rows *sql.Rows) (joined, error) {
		var (
			one    joined
			looked int64
		)

		err := rows.Scan(&one.chat, &one.isOn, &one.Every, &one.Fewest, &one.QuietFrom, &one.QuietTo, &one.Most, &one.Note,
			&one.upto, &looked, &one.problem)
		one.LookedAt = time.Unix(looked, 0)

		return one, err
	}, `
SELECT chat, is_on, every, fewest, quiet_from, quiet_to, most, note, upto, looked, problem FROM azumi_joining `+which, args...)
}

func deleteJoining(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	for _, statement := range []string{`DELETE FROM azumi_joining WHERE chat = ?`, `DELETE FROM azumi_sayings WHERE chat = ?`} {
		_, err := change.ExecContext(ctx, statement, chat)
		if err != nil {
			return fmt.Errorf("delete where the bot joins in: %w", err)
		}
	}

	return nil
}
