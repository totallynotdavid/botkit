package azumi

import (
	"context"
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
	// maxSaying is in characters.
	maxSaying = 2000
)

// joiner has the bot say something that nobody asked for, in the groups that the
// operator chose.
type joiner struct {
	store    joiningStore
	journal  *journal
	switches *module.Switches
	zone     *time.Location
	log      *slog.Logger
	// joinIn says something about what was heard, or nothing, and returns it.
	joinIn func(ctx context.Context, transport messaging.Transport, place messaging.Message, heard, note string) (string, error)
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

	return j.store.covers(ctx, chat)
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
	groups, err := j.store.on(ctx)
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

			err = j.store.fail(ctx, one.chat, firstOf(err.Error(), maxProblem))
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

	return j.store.claim(ctx, one, now)
}

// see fills in how the group stands at now.
func (j joiner) see(ctx context.Context, one *joined, now time.Time) error {
	count, newest, err := j.journal.amongThemselves(ctx, one.chat, one.upto)
	if err != nil {
		return err
	}

	one.New, one.Newest, one.Day = count, newest, unasked.DayOf(now.In(j.zone))
	one.Spoken, err = j.store.countSayings(ctx, one.chat, midnight(now, j.zone, 0))

	return err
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

	return j.store.finish(ctx, one.chat, last.number, firstOf(said, maxSaying), now)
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
