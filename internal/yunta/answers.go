package yunta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // for a host without the timezone database.

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/drawing"
	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/internal/youtube"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	limitsFeature = "limits"
	quotedFeature = "quoted messages"
	searchFeature = "web search"

	defaultTimeout = 3 * time.Minute
	saveTimeout    = 5 * time.Second

	resetDone = "Done, I forgot this conversation. I still have what I was asked to remember."
	tangled   = "I got tangled up with that one. Could you ask me again?"

	// partPause is between two messages that the bot sends in one go.
	partPause = 1200 * time.Millisecond
	// keptLines is how much of what the bot joined stays in its conversation.
	keptLines = 15
	// wordless is what the operator reads when only a tool spoke.
	wordless = "(No words, only what a tool sent.)"
)

// resetWord starts the message that ends a conversation. People type it after the
// tag, so it is no command of the kit.
var resetWord = regexp.MustCompile(`(?i)^/reset\b`)

// answers is the module that everything else of the bot is reached through.
type answers struct {
	model    ai.Model
	about    about
	tools    module.Toolbox
	switches *module.Switches
	history  history
	journal  *journal
	limits   limits
	usage    usage

	zone    *time.Location
	direct  bool
	timeout time.Duration
	log     *slog.Logger
}

// newAnswers is a module.New.
func newAnswers(ctx context.Context, host module.Host) (module.Module, error) {
	return build(ctx, host, outside{allowed: openweb.IsPublic, ytdlp: youtube.Find()})
}

// outside is what the bot reaches the web through.
type outside struct {
	// allowed accepts the addresses that the bot may open.
	allowed func(netip.AddrPort) bool
	// ytdlp is the path of yt-dlp, or "" without one.
	ytdlp string
}

// build puts the bot together. Its module has no name, because a bot that does not
// answer is one that is off.
func build(ctx context.Context, host module.Host, world outside) (module.Module, error) {
	name := host.Env.String("YUNTA_MODEL", "claude-haiku-5-5")
	model, unknown := ai.New(
		host.Env.Required("YUNTA_API_KEY"), host.Env.String("YUNTA_API_URL", "https://api.anthropic.com"), name,
	)
	zone, noZone := time.LoadLocation(host.Env.String("YUNTA_TIME_ZONE", "UTC"))

	helped := supporters{database: host.Database, chipIn: strings.TrimSpace(host.Env.String("YUNTA_CHIP_IN", ""))}
	perMinute := host.Env.Int("YUNTA_PER_MINUTE", 1, 1)

	bot := &answers{
		model:    model,
		switches: host.Switches,
		history:  history{database: host.Database},
		limits: limits{
			database: host.Database, supporters: helped, perMinute: perMinute,
			forSupporters: max(host.Env.Int("YUNTA_PER_MINUTE_SUPPORTERS", supportersPerMinute, 1), perMinute),
		},
		usage:   usage{database: host.Database, zone: zone, log: host.Log},
		zone:    zone,
		direct:  host.Env.Bool("YUNTA_DIRECT_CHATS", false),
		timeout: host.Env.Duration("YUNTA_TIMEOUT", defaultTimeout, time.Second),
		log:     host.Log,
	}
	bot.about = about{model: name, direct: bot.direct}
	paid := newCoffee(host, helped)
	files := openweb.NewFiles(world.allowed)
	sent := &sending{
		files: files, usage: bot.usage, log: host.Log, tts: host.TTS,
		voices: strings.Fields(strings.ReplaceAll(host.Env.String("YUNTA_VOICES", defaultVoices), ",", " ")),
	}
	taken := &pictures{log: host.Log}
	shared := &stickers{
		shelf: shelf{database: host.Database}, switches: host.Switches, usage: bot.usage, log: host.Log, direct: bot.direct,
		model: model, modelName: name, files: files,
		artist: drawing.New(
			host.Env.String("YUNTA_IMAGE_API_KEY", ""), host.Env.String("YUNTA_IMAGE_API_URL", "https://api.openai.com/v1"),
			host.Env.String("YUNTA_IMAGE_MODEL", "gpt-image-1"),
		),
	}
	coding := hub{
		database: host.Database, vault: host.Vault, shelf: shared.shelf, log: host.Log,
		address: host.Env.String("YUNTA_GITHUB_API_URL", "https://api.github.com"),
	}

	notes := &journal{database: host.Database, model: model, modelName: name, usage: bot.usage, log: host.Log}
	bot.journal = notes
	summed := summaries{
		database: host.Database, journal: notes, switches: host.Switches, nameChat: host.NameChat, zone: zone, log: host.Log,
	}
	joining := joiner{
		database: host.Database, journal: notes, switches: host.Switches, zone: zone, log: host.Log, joinIn: bot.joinIn,
	}
	removing := &removals{database: host.Database, log: host.Log}
	voted, halfABoard := newLeaderboard(host)

	notes.readers = append(notes.readers, summed.reads, joining.reads)

	// Only now, so that the bot names every other bad setting with these.
	if unknown != nil {
		return module.Module{}, fmt.Errorf("YUNTA_MODEL: %w", unknown)
	}

	if noZone != nil {
		return module.Module{}, fmt.Errorf("YUNTA_TIME_ZONE: %w", noZone)
	}

	if halfABoard != nil {
		return module.Module{}, halfABoard
	}

	voted.journal, voted.history, voted.pictures, voted.zone = notes, bot.history, taken, zone

	watched := &videos{usage: bot.usage, log: host.Log, model: model, modelName: name, stickers: shared}

	err := errors.Join(shared.equip(ctx, host.TTS), sent.equip(ctx),
		taken.equip(ctx, openweb.Dialer(world.allowed)), watched.equip(ctx, world.ytdlp))
	if err != nil {
		return module.Module{}, err
	}

	watched.converter = sent.converter

	_, err = host.Database.ExecContext(ctx,
		historySchema+limitsSchema+memorySchema+checklistSchema+remindersSchema+usageSchema+shelfSchema+
			supportersSchema+roadmapSchema+githubSchema+journalSchema+summariesSchema+joiningSchema+removalsSchema+leaderboardSchema)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the tables: %w", err)
	}

	answering := "Answers in groups when someone tags it or replies to it."
	if bot.direct {
		answering = "Answers in private chats, and in groups when someone tags it or replies to it."
	}

	planned := roadmap{database: host.Database, supporters: helped}

	return module.Module{
		Front:     front{switches: host.Switches, roadmap: planned, chipIn: helped.chipIn, url: host.URL, log: host.Log}.module(),
		Equip:     func(tools module.Toolbox) { bot.tools = tools },
		Wants:     bot.wants,
		OnMessage: bot.handle,
		OnDelete:  deleteConversation,
		Carries: []module.Cargo{
			{Title: "Conversations", Stays: "What was said in one chat would make no sense in another."},
			{Title: "Settings of a group", Stays: "Summaries, joining in, removals and the leaderboard have a page each, where you add the other group."},
		},
		Jobs: []module.Job{
			{Name: "forget old calls", Every: keepCalls, Always: true, Run: bot.limits.prune},
			{Name: "look at new stickers", Every: lookAtStickers, Run: shared.lookAtNew},
		},
		Parts: slices.Concat([]module.Module{
			{Name: "answers", Fixed: true, About: answering},
			{Name: "about itself", Fixed: true, About: "Knows what it is, what it can do now and what it runs on, and says so when someone asks."},
			{Name: "connection", Fixed: true, About: "Connects again on its own when a chat service drops it."},
			{Name: limitsFeature, About: "Limits how many messages a minute each person gets answered.", Page: bot.limits.page()},
			{Name: quotedFeature, About: "Sees the message that someone replies to when they tag the bot."},
			{Name: searchFeature, About: "Searches the web for what may have changed."},
			memories{database: host.Database, zone: zone}.module(),
			checklist{database: host.Database}.module(),
			reminders{database: host.Database, zone: zone, carryOut: bot.carryOut}.module(),
			reactions{log: host.Log}.module(),
			bot.usage.module(),
			helped.module(paid),
			planned.module(),
			notes.module(),
			summed.module(),
			joining.module(),
			removing.module(),
		}, sent.modules(), watched.modules(), taken.modules(), shared.modules(), coding.modules(ctx), voted.modules()),
	}, nil
}

func (a *answers) wants(msg messaging.Message) bool {
	return msg.ForBot() && (msg.Group || a.direct) && strings.TrimSpace(msg.Text) != ""
}

func (a *answers) handle(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	isAllowed, err := a.allow(ctx, msg, chat)
	if err != nil || !isAllowed {
		return err
	}

	// A receipt is a courtesy, which must not cost the answer.
	err = chat.MarkRead(ctx)
	if err != nil {
		a.log.WarnContext(ctx, "could not mark a message as read", "error", err)
	}

	if resetWord.MatchString(msg.WithoutTag()) {
		return a.reset(ctx, msg, chat)
	}

	return a.answer(ctx, msg, chat)
}

// allow reports whether the author may ask now. It tells them how long to wait
// once, and leaves what else they write in that minute unanswered.
func (a *answers) allow(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (bool, error) {
	if !a.switches.On(limitsFeature) {
		return true, nil
	}

	refused, err := a.limits.ask(ctx, msg.User, msg.Time)
	if err != nil || refused == nil {
		return err == nil, err
	}

	if !refused.isFirst {
		return false, nil
	}

	_, err = chat.Notify(ctx, refused.String())

	return false, err
}

func (a *answers) reset(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	err := a.history.clear(ctx, msg.Chat)
	if err != nil {
		return err
	}

	_, err = chat.Notify(ctx, resetDone)

	return err
}

func (a *answers) answer(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	stop := chat.ShowTyping(ctx)
	defer stop()

	reply, failure := a.think(ctx, forAnswer, ai.Prompt{
		Message: msg, Chat: chat, Asked: a.question(ctx, msg, chat), Tools: a.tools,
	})

	stop()

	if failure != nil {
		return errors.Join(failure, a.apologize(ctx, reply, chat))
	}

	// Without text, a tool gave the answer.
	if reply.Answer != "" {
		_, err := chat.Notify(ctx, reply.Answer)
		if err != nil {
			return err
		}
	}

	return a.keep(ctx, msg, reply)
}

// carryOut answers a reminder as if its owner had asked for the task just now, but
// without a message to reply to. It reports false when it failed and did nothing.
// Nobody waits for it, so a failure is only logged.
func (a *answers) carryOut(ctx context.Context, transport messaging.Transport, due *reminder, now time.Time) bool {
	msg := messaging.Message{
		Chat: due.chat, Community: due.community, Group: due.isGroup, Time: now,
		Sender: due.person, User: due.person, PushName: due.name, Text: due.task,
	}
	chat := messaging.NewUnaskedChat(transport, msg)

	reply, err := a.think(ctx, forAnswer, ai.Prompt{
		Message: msg, Chat: chat, Asked: ai.Question{At: now, From: due.name, Text: dueNow + "\n" + due.task}, Tools: a.tools,
	})
	if err == nil && reply.Answer != "" {
		err = chat.SendTo(ctx, due.chat, reply.Answer)
	}

	if err != nil {
		a.log.ErrorContext(ctx, "could not carry out a reminder", "error", err)

		return reply.Used.Acted()
	}

	err = a.keep(ctx, msg, reply)
	if err != nil {
		a.log.ErrorContext(ctx, "could not keep what a reminder did", "error", err)
	}

	return true
}

// joinIn says something in the chat of place, which nobody asked for, or nothing when
// the model has nothing to add to what it heard. It returns what it said.
func (a *answers) joinIn(
	ctx context.Context, transport messaging.Transport, place messaging.Message, heard, note string,
) (string, error) {
	chat := messaging.NewUnaskedChat(transport, place)

	reply, err := a.think(ctx, forJoining, ai.Prompt{
		Message: place, Chat: chat, Asked: ai.Question{At: place.Time, Text: unasked.Invite(heard, note)},
		Tools: a.tools.Unasked(), Silent: true,
	})

	var said []string
	if err == nil {
		said, err = sayEach(ctx, chat, place.Chat, unasked.Parts(reply.Answer))
	}

	if len(said) == 0 && !reply.Used.Acted() {
		if errors.Is(err, ai.ErrNoAnswer) {
			return "", nil
		}

		return "", err
	}

	// What people saw counts, also when the rest of it failed.
	reply.Question.Text = unasked.Kept(lastLines(heard, keptLines))
	reply.Answer = strings.Join(said, "\n\n")

	err = errors.Join(err, a.keep(ctx, place, reply))
	if err != nil {
		a.log.ErrorContext(ctx, "could not finish joining in", "error", err)
	}

	if reply.Answer == "" {
		return wordless, nil
	}

	return reply.Answer, nil
}

// sayEach sends the parts one by one, as a person does, and returns those that went.
func sayEach(ctx context.Context, chat *messaging.Chat, place messaging.Address, parts []string) ([]string, error) {
	for index, part := range parts {
		if index > 0 {
			select {
			case <-ctx.Done():
				return parts[:index], fmt.Errorf("say the rest: %w", ctx.Err())
			case <-time.After(partPause):
			}
		}

		err := chat.SendTo(ctx, place, part)
		if err != nil {
			return parts[:index], err
		}
	}

	return parts, nil
}

func lastLines(text string, most int) string {
	lines := strings.Split(text, "\n")

	return strings.Join(lines[max(0, len(lines)-most):], "\n")
}

// keep adds reply to the conversation, and to what the bot keeps of the chat. The person has it by now, so a stopping bot
// still saves it.
func (a *answers) keep(ctx context.Context, msg messaging.Message, reply ai.Reply) error {
	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	return errors.Join(a.history.save(saving, msg, reply.Exchange), a.journal.answered(saving, msg, reply.Answer))
}

// think asks the model. It adds to the prompt what is the same whatever the kind of
// the call: the rules, the conversation of the chat, and the search.
func (a *answers) think(ctx context.Context, kind string, prompt ai.Prompt) (ai.Reply, error) {
	past, err := a.history.of(ctx, prompt.Message.Chat)
	if err != nil {
		return ai.Reply{}, err
	}

	prompt.Rules, prompt.Situation = a.rules(), a.situation(prompt.Message)
	prompt.Past, prompt.Zone = past, a.zone
	prompt.Search = a.switches.On(searchFeature)

	thinking, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	reply, err := a.model.Answer(thinking, prompt)
	if reply.Answer != "" {
		reply.Answer = withSources(reply.Answer, reply.Sources)
	}

	took := reply.Usage
	a.log.InfoContext(ctx, "asked the model",
		"for", kind, "dollars", took.Cost.String(), "input", took.Input, "cached", took.Cached, "output", took.Output,
		"searches", took.Searches, "exchanges", len(past), "answered", err == nil)

	if took != (ai.Usage{}) {
		a.usage.count(ctx, &spent{Usage: took, kind: kind, model: a.about.model}, prompt.Message.Time)
	}

	return reply, err
}

// apologize says that there is no answer, unless a tool has already done what the
// person sees.
func (a *answers) apologize(ctx context.Context, reply ai.Reply, chat *messaging.Chat) error {
	if reply.Used.Acted() {
		return nil
	}

	_, err := chat.Notify(ctx, tangled)

	return err
}

// withSources adds the pages that the answer cites and does not name. They are bare
// links, which a phone shows with a preview.
func withSources(text string, sources []ai.Source) string {
	var missing []string

	for _, cited := range sources {
		if !strings.Contains(text, cited.Page) {
			missing = append(missing, cited.Page)
		}
	}

	if len(missing) == 0 {
		return text
	}

	return text + "\n\n" + strings.Join(missing, "\n")
}
