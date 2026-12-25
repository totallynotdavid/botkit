package yunta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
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
	limits   limits

	zone    *time.Location
	direct  bool
	timeout time.Duration
	log     *slog.Logger
}

// newAnswers is a module.New. The module has no name, because a bot that does not
// answer is one that is off.
func newAnswers(ctx context.Context, host module.Host) (module.Module, error) {
	name := host.Env.String("YUNTA_MODEL", "claude-haiku-5-5")
	model, unknown := ai.New(
		host.Env.Required("YUNTA_API_KEY"), host.Env.String("YUNTA_API_URL", "https://api.anthropic.com"), name,
	)
	zone, noZone := time.LoadLocation(host.Env.String("YUNTA_TIME_ZONE", "UTC"))

	bot := &answers{
		model:    model,
		switches: host.Switches,
		history:  history{database: host.Database},
		limits:   limits{database: host.Database, perMinute: host.Env.Int("YUNTA_PER_MINUTE", 1, 1)},
		zone:     zone,
		direct:   host.Env.Bool("YUNTA_DIRECT_CHATS", false),
		timeout:  host.Env.Duration("YUNTA_TIMEOUT", defaultTimeout, time.Second),
		log:      host.Log,
	}
	bot.about = about{model: name, perMinute: bot.limits.perMinute, direct: bot.direct}

	// Only now, so that the bot names every other bad setting with these.
	if unknown != nil {
		return module.Module{}, fmt.Errorf("YUNTA_MODEL: %w", unknown)
	}

	if noZone != nil {
		return module.Module{}, fmt.Errorf("YUNTA_TIME_ZONE: %w", noZone)
	}

	_, err := host.Database.ExecContext(ctx, historySchema+limitsSchema)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the tables: %w", err)
	}

	return module.Module{
		Equip:     func(tools module.Toolbox) { bot.tools = tools },
		Wants:     bot.wants,
		OnMessage: bot.handle,
		OnDelete:  deleteConversation,
		Jobs:      []module.Job{{Name: "forget old calls", Every: keepCalls, Always: true, Run: bot.limits.prune}},
		Parts: []module.Module{
			{Name: limitsFeature, About: "Limits how many messages a minute each person gets answered.", Page: bot.limits.page()},
			{Name: quotedFeature, About: "Sees the message that someone replies to when they tag the bot."},
			{Name: searchFeature, About: "Searches the web for what may have changed."},
		},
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

	past, err := a.history.of(ctx, msg.Chat)
	if err != nil {
		return err
	}

	asked := a.question(ctx, msg, chat)

	reply, failure := a.think(ctx, ai.Prompt{
		Rules: a.rules(), Situation: situation(msg), Past: past, Asked: asked, Zone: a.zone,
		Tools: a.tools, Message: msg, Chat: chat, Search: a.switches.On(searchFeature),
	})

	stop()

	if failure != nil {
		return errors.Join(failure, a.apologize(ctx, reply, chat))
	}

	// Without text, a tool gave the answer.
	if reply.Answer != "" {
		reply.Answer = withSources(reply.Answer, reply.Sources)

		_, err = chat.Notify(ctx, reply.Answer)
		if err != nil {
			return err
		}
	}

	// The person has the answer by now, so a stopping bot still saves it.
	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	return a.history.save(saving, msg, reply.Exchange)
}

func (a *answers) think(ctx context.Context, prompt ai.Prompt) (ai.Reply, error) {
	thinking, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	reply, err := a.model.Answer(thinking, prompt)
	took := reply.Usage

	a.log.InfoContext(ctx, "asked the model",
		"dollars", took.Cost.String(), "input", took.Input, "cached", took.Cached, "output", took.Output,
		"searches", took.Searches, "exchanges", len(prompt.Past), "answered", err == nil)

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
