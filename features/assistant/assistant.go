// Package assistant is the module that answers whoever tags the bot, with Claude.
// It can use the tools of all modules in the bot.
package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// keep is how long a reply to an answer still continues its thread.
	keep         = 30 * 24 * time.Hour
	cleanupEvery = 24 * time.Hour
	saveTimeout  = 5 * time.Second

	remindersName = "reminders"
	listName      = "list"
	toneName      = "tone"

	defaultTimeout        = 3 * time.Minute
	defaultPersonCents    = 10
	defaultCommunityCents = 300
)

type assistant struct {
	model ai.Model
	// tools are those of the bot, besides the web search.
	tools     module.Toolbox
	threads   threads
	memories  memories
	zones     zones
	tones     tones
	reminders reminders
	checklist checklist
	digests   digests
	joining   joining
	spending  spending
	hearing   hearing
	timeout   time.Duration
	log       *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	model, unknown := ai.New(
		host.Env.Required("ASSISTANT_API_KEY"),
		host.Env.String("ASSISTANT_API_URL", "https://api.anthropic.com"),
		host.Env.String("ASSISTANT_MODEL", "claude-haiku-5-5"),
	)

	bot := &assistant{
		model:     model,
		threads:   threads{database: host.Database},
		memories:  memories{database: host.Database},
		zones:     zones{database: host.Database},
		tones:     tones{database: host.Database},
		reminders: reminders{database: host.Database, zones: zones{database: host.Database}},
		checklist: checklist{database: host.Database},
		spending: spending{
			database:  host.Database,
			person:    ai.Cents(host.Env.Int("ASSISTANT_PERSON_CENTS_PER_DAY", defaultPersonCents, 1)),
			community: ai.Cents(host.Env.Int("ASSISTANT_COMMUNITY_CENTS_PER_MONTH", defaultCommunityCents, 1)),
		},
		hearing: hearing{speech: host.Speech},
		timeout: host.Env.Duration("ASSISTANT_TIMEOUT", defaultTimeout, time.Second),
		log:     host.Log,
	}

	bot.digests = digests{
		database: host.Database, zones: bot.zones, spending: bot.spending, model: bot.model, log: host.Log,
	}

	bot.joining = joining{
		database: host.Database, zones: bot.zones, recent: newRecent(), log: host.Log,
		think: bot.thinkUnasked, save: bot.threads.save,
	}

	// Only now, so that the bot names every other bad setting with this one.
	if unknown != nil {
		return module.Module{}, fmt.Errorf("ASSISTANT_MODEL: %w", unknown)
	}

	_, err := host.Database.ExecContext(ctx, threadsSchema+spendingSchema+memoriesSchema+zonesSchema+tonesSchema+remindersSchema+checklistSchema+digestsSchema+joiningSchema)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the tables: %w", err)
	}

	err = module.AddColumn(ctx, host.Database, "assistant_exchanges", "asker", "TEXT NOT NULL DEFAULT ''")
	if err != nil {
		return module.Module{}, fmt.Errorf("update the table of exchanges: %w", err)
	}

	err = module.AddColumn(ctx, host.Database, "assistant_exchanges", "used", "TEXT NOT NULL DEFAULT '[]'")
	if err != nil {
		return module.Module{}, fmt.Errorf("update the table of exchanges: %w", err)
	}

	return module.Module{
		Name:  "assistant",
		About: "Answers whoever tags the bot, with AI.",
		Commands: []module.Command{{
			Name:        "spent",
			Description: "Show how much of the limits you and this community have used",
			Usage:       "spent",
			Place:       module.InBoth,
			Run:         bot.spent,
		}, {
			Name:        "reset",
			Description: "Forget the conversations of this chat, and keep the rest",
			Usage:       "reset",
			Place:       module.InBoth,
			Run:         bot.reset,
		}},
		Tools:     bot.zones.tools(),
		Equip:     func(tools module.Toolbox) { bot.tools = tools },
		Wants:     messaging.Message.ForBot,
		OnMessage: bot.answer,
		OnMove:    moveChat,
		OnDelete:  deleteChat,
		Page:      bot.spending.page(),
		Jobs:      []module.Job{{Name: "forget old threads", Every: cleanupEvery, Always: true, Run: bot.forget}},
		Parts:     bot.parts(),
	}, nil
}

// parts are what the operator can switch off while the bot still answers.
func (a *assistant) parts() []module.Module {
	return []module.Module{{
		Name:  "memory",
		About: "Remembers facts about a chat when someone asks for it.",
		Commands: []module.Command{{
			Name:        "memories",
			Description: "Show what I remember in this chat",
			Usage:       "memories",
			Place:       module.InBoth,
			Run:         a.recall,
		}},
		Tools: a.memories.tools(),
		Guide: "When a new fact replaces a remembered one, forget the old one too.",
		Knows: a.memories.known,
		Page:  a.memories.page(),
	}, {
		Name:  remindersName,
		About: "Reminds people at the time they chose, once or again and again.",
		Commands: []module.Command{{
			Name:        remindersName,
			Description: "Show the reminders of this chat",
			Usage:       remindersName,
			Place:       module.InBoth,
			Run:         a.upcoming,
		}},
		Tools: a.reminders.tools(),
		Knows: a.reminders.known,
		Page:  a.reminders.page(),
		Jobs:  []module.Job{{Name: "send reminders", Every: time.Minute, Run: a.reminders.sendDue}},
	}, {
		Name:  listName,
		About: "Keeps one list for each chat, such as for shopping.",
		Commands: []module.Command{{
			Name:        listName,
			Description: "Show the list of this chat",
			Usage:       listName,
			Place:       module.InBoth,
			Run:         a.list,
		}},
		Tools: a.checklist.tools(),
		Knows: a.checklist.known,
		Page:  a.checklist.page(),
	}, {
		Name:     toneName,
		About:    "Lets each chat choose how the bot sounds.",
		Commands: []module.Command{a.tones.command()},
		Tools:    a.tones.tools(),
		Knows:    a.tones.known,
		Page:     a.tones.page(),
	}, {
		Name:     "digests",
		About:    "Posts a daily or weekly summary in the chats that ask for one.",
		Commands: []module.Command{a.digests.command()},
		Overhear: a.digests.hear,
		Page:     a.digests.page(),
		Jobs:     []module.Job{{Name: "write digests", Every: digestEvery, Run: a.digests.run}},
	}, {
		Name:     joiningName,
		About:    "Joins in without a tag, in the groups that ask for it.",
		Commands: []module.Command{a.joining.command()},
		Overhear: a.joining.hear,
		Page:     a.joining.page(),
		Jobs:     []module.Job{{Name: "join in", Every: joinEvery, Run: a.joining.run}},
	}, {
		Name:  "reactions",
		About: "Reacts to messages with an emoji.",
		Tools: reactionTools(),
	}}
}

func (a *assistant) answer(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	past, err := a.threads.behind(ctx, msg)
	if err != nil {
		return err
	}

	asked, err := a.hearing.ask(ctx, msg, chat, past.found())
	if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
		return chat.Send(ctx, refusal.Text)
	}

	if err != nil {
		return err
	}

	zone, err := a.zones.of(ctx, msg.Chat)
	if err != nil {
		return err
	}

	allowed, err := a.spending.reserve(ctx, msg, a.model.Hold())
	if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
		return chat.Send(ctx, refusal.Text)
	}

	if err != nil {
		return err
	}

	stop := chat.ShowTyping(ctx)
	made, err := a.think(ctx, allowed.hold, ai.Prompt{
		Rules: instructions, Situation: situationIn(zone, allowed.frugal), Past: past.exchanges, Asked: asked, Zone: zone,
		Tools: a.tools, Message: msg, Chat: chat, Search: !allowed.frugal,
	})

	stop()

	if err != nil {
		return errors.Join(err, chat.Send(ctx, "I could not answer that. Try again later."))
	}

	var sent messaging.Sent

	// Without text, a tool gave the answer.
	if made.Answer != "" {
		sent, err = chat.Post(ctx, made.Answer)
		if err != nil {
			return err
		}
	}

	// The user has the answer by now, so a stopping bot still saves it.
	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	return a.threads.save(saving, msg, sent, past.last, made)
}

// thinkUnasked answers text, which nobody wrote. The chat pays in the place of a
// person, and the paid web search is only for those who ask.
func (a *assistant) thinkUnasked(
	ctx context.Context, transport messaging.Transport, due restraint, text string, now time.Time,
) (ai.Exchange, error) {
	zone, err := a.zones.of(ctx, due.chat)
	if err != nil {
		return ai.Exchange{}, err
	}

	place := messaging.Message{Chat: due.chat, User: due.chat, Community: due.community, Group: true, Time: now}

	allowed, err := a.spending.reserve(ctx, place, a.model.Hold())
	if err != nil {
		return ai.Exchange{}, err
	}

	return a.think(ctx, allowed.hold, ai.Prompt{
		Rules: instructions, Situation: situationIn(zone, true), Asked: ai.Question{At: now, Text: text}, Zone: zone,
		Tools: a.tools.Unasked(), Message: place, Chat: messaging.NewUnaskedChat(transport, place), Silent: true,
	})
}

// think asks the model, and puts what that cost in place of hold.
func (a *assistant) think(ctx context.Context, hold int64, prompt ai.Prompt) (ai.Exchange, error) {
	thinking, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	reply, failure := a.model.Answer(thinking, prompt)
	took := reply.Usage

	a.log.InfoContext(ctx, "asked the model",
		"dollars", took.Cost.String(), "input", took.Input, "cached", took.Cached, "output", took.Output,
		"searches", took.Searches, "exchanges", len(prompt.Past), "answered", failure == nil)

	// The money is spent whether or not the bot is stopping.
	saving, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancelSave()

	err := a.spending.settle(saving, hold, took.Cost)
	if err != nil {
		return ai.Exchange{}, errors.Join(failure, err)
	}

	reply.Answer = withSources(reply.Answer, reply.Sources)

	return reply.Exchange, failure
}

// withSources adds the links under text. They follow a sign, because the answer can
// be in any language.
func withSources(text string, sources []ai.Source) string {
	if text == "" || len(sources) == 0 {
		return text
	}

	links := make([]string, 0, len(sources))
	for _, cited := range sources {
		links = append(links, cited.Link())
	}

	return text + "\n\n🔗 " + strings.Join(links, ", ")
}

func (a *assistant) spent(ctx context.Context, req module.Request) error {
	used, err := a.spending.used(ctx, req.Message)
	if err != nil {
		return err
	}

	place := "This community"
	if !req.Message.Group {
		place = "All direct chats"
	}

	return req.Reply(ctx, "You: $%s of $%s in the last 24 hours.\n%s: $%s of $%s in the last 30 days.",
		used.person, a.spending.person, place, used.community, a.spending.community)
}

func (a *assistant) recall(ctx context.Context, req module.Request) error {
	kept, err := a.memories.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if len(kept) == 0 {
		return req.Reply(ctx, "I remember nothing in this chat. Tag me and ask me to remember something.")
	}

	lines := make([]string, 0, len(kept))
	for _, one := range kept {
		lines = append(lines, "- "+one.text)
	}

	return req.Reply(ctx, "%s", strings.Join(lines, "\n"))
}

func (a *assistant) upcoming(ctx context.Context, req module.Request) error {
	planned, err := a.reminders.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if len(planned) == 0 {
		return req.Reply(ctx, "There are no reminders in this chat. Tag me and ask for one.")
	}

	lines := make([]string, 0, len(planned))
	for index := range planned {
		lines = append(lines, "- "+planned[index].when()+": "+planned[index].text)
	}

	return req.Reply(ctx, "%s", strings.Join(lines, "\n"))
}

func (a *assistant) list(ctx context.Context, req module.Request) error {
	items, err := a.checklist.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if len(items) == 0 {
		return req.Reply(ctx, "The list of this chat is empty. Tag me and tell me what to add.")
	}

	lines := make([]string, 0, len(items))
	for _, one := range items {
		lines = append(lines, one.String())
	}

	return req.Reply(ctx, "%s", strings.Join(lines, "\n"))
}

// reset ends the threads of everyone in the chat, so in a group it takes someone
// who manages it.
func (a *assistant) reset(ctx context.Context, req module.Request) error {
	if req.Message.Group {
		err := req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return err
		}
	}

	err := a.threads.reset(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "I forgot the conversations of this chat. I still have its memories, reminders and list.")
}

func (a *assistant) forget(ctx context.Context, _ messaging.Transport, now time.Time) error {
	return errors.Join(
		a.threads.forget(ctx, now.Add(-keep)),
		a.spending.forget(ctx, now.Add(-communityWindow)),
		a.digests.forget(ctx, now.Add(-keepHeard)),
	)
}

func moveChat(ctx context.Context, change *sql.Tx, move module.Move) error {
	return errors.Join(moveSpending(ctx, change, move), moveReminders(ctx, change, move), moveDigest(ctx, change, move),
		moveJoining(ctx, change, move))
}

func deleteChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	for _, query := range []string{
		`DELETE FROM assistant_exchanges WHERE chat = ?`,
		`DELETE FROM assistant_memories WHERE chat = ?`,
		`DELETE FROM assistant_zones WHERE chat = ?`,
		`DELETE FROM assistant_tones WHERE chat = ?`,
		`DELETE FROM assistant_reminders WHERE chat = ?`,
		`DELETE FROM assistant_items WHERE chat = ?`,
		`DELETE FROM assistant_joining WHERE chat = ?`,
	} {
		_, err := change.ExecContext(ctx, query, place)
		if err != nil {
			return fmt.Errorf("delete what the bot keeps about a chat: %w", err)
		}
	}

	return dropDigest(ctx, change, place)
}
