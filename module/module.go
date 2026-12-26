// Package module is what a feature of a bot is written with. A module is one
// feature: its commands, what it does with other messages and when a member
// joins, its jobs, the HTTP requests it answers and its tables. A bot is a list of modules, which
// botkit.Main runs.
//
//	func hello(context.Context, module.Host) (module.Module, error) {
//		return module.Module{Commands: []module.Command{{
//			Name:        "hello",
//			Description: "Say hello.",
//			Usage:       "hello",
//			Place:       module.InBoth,
//			Run: func(ctx context.Context, req module.Request) error {
//				return req.Reply(ctx, "Hello!")
//			},
//		}}}, nil
//	}
package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/risinghq/botkit/internal/command"
	"github.com/risinghq/botkit/messaging"
)

// Host is what a bot gives its modules. A module creates its own tables in
// Database, which the other modules share, and reads no other module's.
type Host struct {
	Database *sql.DB
	Log      *slog.Logger
	// Prefix starts a command.
	Prefix string
	// Commands are the names of the commands that people can type. Nil is all of
	// them, and the help. A name that no module has is a programming error, and
	// Build panics.
	Commands []string
	// Speech turns audio into text. It is nil while the operator sets no server
	// for it.
	Speech Transcriber
	// TTS turns text into audio. It is nil while the operator sets no server
	// for it.
	TTS Synthesizer
	// Owns reports whether user is one of the people who run the bot, whom the
	// operator names in BOTKIT_OWNERS. It is nil in a bot that has none.
	Owns func(ctx context.Context, user messaging.Address) (bool, error)
	// Switches turn the modules of the bot off and on. Build sets it.
	Switches *Switches
	// NameChat names a chat or a community as people see it now, such as
	// "#general, Plaza", or by its address when the service does not tell. Build sets it.
	NameChat func(ctx context.Context, transport messaging.Transport, chat messaging.Address) string
	// Site is set in a bot whose website is open. The kit then keeps the names of the
	// people who write to the bot, to show them there.
	Site bool
	// URL is where the web reaches the hooks of the bot, such as
	// "https://bot.example.org", or empty when the operator has not said.
	URL string
	// Password is that of the website, which protects what Vault seals. Build takes it
	// away from the modules.
	Password string
	// Vault encrypts the secrets of the modules. Build sets it. It is nil in a bot
	// without a Password.
	Vault *Vault
	// Env reads the settings that the module takes from the operator. Build gives
	// a Host without one an empty Env, where every setting is unset.
	Env *Env
}

// MaxRecordingMB is the largest recording for a Transcriber, in megabytes. OpenAI
// takes no larger one.
const MaxRecordingMB = 25

// Transcriber writes down what is said in audio of the given MIME type.
type Transcriber interface {
	Transcribe(ctx context.Context, audio []byte, mimeType string) (string, error)
}

// Synthesizer speaks, as audio.
type Synthesizer interface {
	Synthesize(ctx context.Context, words Utterance) ([]byte, error)
}

// Utterance is what a Synthesizer says, and how.
type Utterance struct {
	Text string
	// Language is two letters, or empty when it is unknown.
	Language string
	// Voice is what the server calls one, or empty for the voice that the operator
	// set.
	Voice string
	// Manner tells how to speak, such as slowly and warmly, or is empty. Not every
	// model follows it.
	Manner string
}

// IsOwner reports whether user is one of the people who run the bot.
func (h Host) IsOwner(ctx context.Context, user messaging.Address) (bool, error) {
	if h.Owns == nil {
		return false, nil
	}

	return h.Owns(ctx, user)
}

// Module is one feature of a bot. Every field is optional.
type Module struct {
	// Name lets the operator switch the module off, such as "polls". It is unique in
	// the bot. While it is off, only OnMove, OnDelete, Close and the jobs that are
	// Always run. A module without a name has no switch.
	Name string
	// About tells the operator in one sentence what the module does.
	About string
	// Fixed is for what makes the bot what it is. The operator sees the module and
	// cannot switch it off.
	Fixed bool
	// Needs is what the operator has to set before the module can run, such as
	// "GITHUB_TOKEN" or "ffmpeg on the server". While it is not empty, the module does
	// not run, its Parts are left out, and the website says why.
	Needs string
	// Parts are modules inside this one, each with a switch of its own. They are off
	// while this one is.
	Parts    []Module
	Commands []Command
	// Tools are what the module lets an AI do. Two of a bot with the same name are
	// a programming error, and Build panics.
	Tools []Tool
	// Guide tells an AI how to use the Tools, in the same words in every chat. The
	// AI does not read it while it can use none of them. That of a module without
	// Tools it always reads.
	Guide string
	// Knows is what an AI should know of the module when it answers in chat, such
	// as what people there asked it to remember. Empty is nothing.
	Knows func(ctx context.Context, chat messaging.Address) (string, error)
	// Serves reports whether an AI has the module and its Parts in chat. Where it
	// does not, the AI never hears of them. Nil is every chat.
	Serves func(ctx context.Context, chat messaging.Address) (bool, error)
	// Equip gives a module that has an AI the tools of all modules, its own too,
	// once they are all built. Nothing else of the module runs before it.
	Equip func(tools Toolbox)
	// Screen looks at every message before commands and every other module, and
	// reports whether the bot goes on with it. It gets them one at a time, in
	// order, and cannot ask. Keep it short: the next message waits for it.
	Screen func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (keep bool, err error)
	// OnMessage answers a message that is no command of the bot. The other
	// modules' run even when it fails.
	OnMessage func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error
	// Wants reports whether OnMessage is for msg. Nil takes every message, in
	// direct chats and in communities. The bot drops a message that no command
	// and no module wants before it counts against the sender's rate limit.
	Wants func(msg messaging.Message) bool
	// Overhear reads every message that is no command, in groups and in direct
	// chats, whether or not Wants takes it. It gets them one at a time, in order,
	// and cannot answer. The next message waits for it.
	Overhear func(ctx context.Context, heard messaging.Overheard) error
	// OnJoin runs when a member joins a community. The other modules' run even
	// when it fails.
	OnJoin func(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error
	// OnMove moves what the module keeps about a community in its own tables, as
	// part of change. Settings move on their own.
	OnMove func(ctx context.Context, change *sql.Tx, move Move) error
	// OnDelete drops what the module keeps in its own tables about a place that
	// no longer exists, as part of change. Settings that name it are dropped on
	// their own.
	OnDelete func(ctx context.Context, change *sql.Tx, place messaging.Address) error
	// Carries is what the module keeps for a chat, and whether the operator can take
	// it to another one on the website.
	Carries []Cargo
	Jobs    []Job
	Hooks   []Hook
	// Page is what the website of the bot shows about the module, under its switch.
	Page []Section
	// Glance is what the first page of the website shows of the module: a number or
	// two. It is not read while the module is off.
	Glance func(ctx context.Context, visit Visit) ([]Figure, error)
	// Front is the public page of the bot, while the module is off too. One module at
	// most has it. Without it, the address of the website opens the dashboard.
	Front *Front
	// Close releases what the module holds, after its last use. Nil when it
	// holds nothing.
	Close func() error
}

// New sets a module up.
type New func(ctx context.Context, host Host) (Module, error)

// Built is what a list of modules comes to: what answers messages, and the work
// beside it.
type Built struct {
	App   messaging.App
	Jobs  []Job
	Hooks []Hook
	// Switches turn the named modules off and on.
	Switches *Switches
	// Pages are what the website shows, and Visit is the operator looking at it.
	Pages   []Page
	Glances []Glance
	// Front is the public page, or nil.
	Front *Front
	// Carrier takes what the modules keep for a chat to another one.
	Carrier *Carrier
	Visit   func(transport messaging.Transport, now time.Time) Visit
	// Close releases what the modules hold.
	Close func() error
}

// Build makes a bot of parts. Help lists the commands in the order of parts. Two
// parts with a command of the same name are a programming error, and Build
// panics.
func Build(ctx context.Context, host Host, parts ...New) (Built, error) {
	if host.Env == nil {
		host.Env = NewEnv(func(string) (string, bool) { return "", false })
	}

	queries, err := openTables(ctx, host.Database)
	if err != nil {
		return Built{}, err
	}

	switches, err := openSwitches(ctx, queries)
	if err != nil {
		return Built{}, err
	}

	host.Vault, err = openVault(ctx, queries, host.Password)
	if err != nil {
		return Built{}, err
	}

	places := &places{db: host.Database, queries: queries, known: map[messaging.Address]messaging.Address{}}
	directory := newDirectory(queries, host.Site)

	host.Switches, host.NameChat, host.Password = switches, directory.chat, ""
	all := &assembly{host: host, app: &app{places: places, directory: directory}, switches: switches, carrier: Carrier{places: places}}
	all.toolbox.request = Request{Prefix: host.Prefix, isOwner: host.IsOwner, forget: places.forget}

	for _, part := range parts {
		built, err := part(ctx, host)
		if err != nil {
			return Built{}, errors.Join(host.Env.err(), err, all.close())
		}

		all.add(&built, "", always, nil)
	}

	err = host.Env.err()
	if err != nil {
		return Built{}, errors.Join(err, all.close())
	}

	for _, equip := range all.equip {
		equip(all.toolbox)

		all.app.tools = all.toolbox.tools
	}

	all.app.router = newRouter(host, all.commands)

	return Built{
		App: all.app, Jobs: all.jobs, Hooks: all.hooks, Switches: switches, Close: all.close,
		Pages: all.pages, Glances: all.glances, Front: all.front, Carrier: &all.carrier,
		Visit: func(transport messaging.Transport, now time.Time) Visit {
			return Visit{Transport: transport, Now: now, directory: directory}
		},
	}, nil
}

// newRouter routes to those of the commands that people can type. It is nil when
// there are none: such a bot has no help either, and every message is for its
// listeners.
func newRouter(host Host, commands []command.Command) *command.Router {
	if host.Commands == nil {
		if len(commands) == 0 {
			return nil
		}

		return command.NewRouter(host.Prefix, commands...)
	}

	if len(host.Commands) == 0 {
		return nil
	}

	offered := make([]command.Command, 0, len(host.Commands))

	for _, name := range host.Commands {
		index := slices.IndexFunc(commands, func(one command.Command) bool { return one.Name() == name })
		if index < 0 {
			panic(fmt.Sprintf("module: no module has the command %q", name))
		}

		offered = append(offered, commands[index])
	}

	return command.NewRouterWithoutHelp(host.Prefix, offered...)
}

// assembly is what the modules built so far add up to.
type assembly struct {
	host     Host
	app      *app
	switches *Switches
	commands []command.Command
	toolbox  Toolbox
	equip    []func(Toolbox)
	jobs     []Job
	hooks    []Hook
	pages    []Page
	glances  []Glance
	front    *Front
	carrier  Carrier
	closers  []func() error
}

// add takes a module that is a part of whole. It runs while open does, and an AI
// has it at most where around lets it.
func (a *assembly) add(built *Module, whole string, open gate, around *reach) {
	isOn := a.switches.gate(built, whole, open)

	if built.Needs != "" {
		a.addIdle(built)

		return
	}

	within := around.narrowed(built.Serves)

	for i := range built.Commands {
		a.commands = append(a.commands, &routed{
			Command: built.Commands[i], isOn: isOn, prefix: a.host.Prefix, isOwner: a.host.IsOwner, forget: a.app.places.forget,
		})
	}

	a.addTools(built.Tools, isOn, within)
	a.toolbox.briefs = append(a.toolbox.briefs, brief{
		guide: built.Guide, knows: built.Knows, tools: built.Tools, isOn: isOn, within: within,
	})

	if built.Equip != nil {
		a.equip = append(a.equip, built.Equip)
	}

	if built.Screen != nil {
		a.app.screens = append(a.app.screens, isOn.screen(built.Screen))
	}

	a.addListeners(built, isOn)
	a.addUpkeep(built)
	a.page(built)
	a.glance(built)
	a.addFront(built)
	a.carrier.add(built)

	for _, job := range built.Jobs {
		a.jobs = append(a.jobs, isOn.job(job))
	}

	for _, hook := range built.Hooks {
		a.hooks = append(a.hooks, isOn.hook(hook))
	}

	for i := range built.Parts {
		a.add(&built.Parts[i], built.Name, isOn, within)
	}
}

// addIdle takes of a module that cannot run what looks after the data it has from
// before. The bot asks no permission for the rest.
func (a *assembly) addIdle(built *Module) {
	a.addUpkeep(built)

	for _, job := range built.Jobs {
		if job.Always {
			a.jobs = append(a.jobs, job)
		}
	}
}

func (a *assembly) addListeners(built *Module, isOn gate) {
	if built.OnMessage != nil {
		a.app.listeners = append(a.app.listeners, isOn.listener(built))
	}

	if built.Overhear != nil {
		a.app.overhear = append(a.app.overhear, isOn.overhear(built.Overhear))
	}

	if built.OnJoin != nil {
		a.app.onJoin = append(a.app.onJoin, isOn.onJoin(built.OnJoin))
	}
}

// addUpkeep takes what runs while the module is off too.
func (a *assembly) addUpkeep(built *Module) {
	if built.OnMove != nil {
		a.app.places.onMove = append(a.app.places.onMove, built.OnMove)
	}

	if built.OnDelete != nil {
		a.app.places.onDelete = append(a.app.places.onDelete, built.OnDelete)
	}

	if built.Close != nil {
		a.closers = append(a.closers, built.Close)
	}
}

func (a *assembly) addTools(tools []Tool, isOn gate, within *reach) {
	for index := range tools {
		tool := tools[index]
		if slices.ContainsFunc(a.toolbox.tools, func(other Tool) bool { return other.Name == tool.Name }) {
			panic(fmt.Sprintf("module: tool %q registered twice", tool.Name))
		}

		tool.isOn, tool.within = isOn, within
		a.toolbox.tools = append(a.toolbox.tools, tool)
	}
}

func (a *assembly) close() error {
	failures := make([]error, 0, len(a.closers))
	for _, release := range a.closers {
		failures = append(failures, release())
	}

	return errors.Join(failures...)
}

// app is the messaging.App of a list of modules.
type app struct {
	router *command.Router
	// tools are those an AI of the bot can use. A bot without an AI has none.
	tools     []Tool
	places    *places
	directory *directory
	screens   []screen
	listeners []listener
	overhear  []func(ctx context.Context, heard messaging.Overheard) error
	onJoin    []func(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error
}

// screen is a module's Screen.
type screen = func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (bool, error)

// listener is a module's OnMessage with its Wants.
type listener struct {
	wants  func(msg messaging.Message) bool
	handle func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error
}

func (l listener) takes(msg messaging.Message) bool { return l.wants(msg) }

var (
	_ messaging.App           = (*app)(nil)
	_ messaging.Selective     = (*app)(nil)
	_ messaging.CommandLister = (*app)(nil)
	_ messaging.DutyLister    = (*app)(nil)
	_ messaging.Observer      = (*app)(nil)
	_ messaging.Screener      = (*app)(nil)
	_ messaging.JoinHandler   = (*app)(nil)
	_ messaging.Commander     = (*app)(nil)
)

// Wants implements messaging.Selective.
func (a *app) Wants(msg messaging.Message) bool {
	return a.IsCommand(msg) || slices.ContainsFunc(a.listeners, func(l listener) bool { return l.takes(msg) })
}

// ListCommands implements messaging.CommandLister.
func (a *app) ListCommands() []messaging.CommandSpec {
	if a.router == nil {
		return nil
	}

	return a.router.ListCommands()
}

// ListDuties implements messaging.DutyLister. It counts what is switched off too,
// because the operator can switch it on while the bot runs.
func (a *app) ListDuties() messaging.Duties {
	var duties messaging.Duties
	if a.router != nil {
		duties = a.router.ListDuties()
	}

	for index := range a.tools {
		tool := &a.tools[index]
		if tool.Place == InDirect {
			continue
		}

		duties.InCommunities = true
		duties.Does = append(duties.Does, tool.Does...)
	}

	return duties
}

// Handle implements messaging.App.
func (a *app) Handle(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
	if msg.Group {
		err := a.places.settle(ctx, msg.Chat, msg.Community)
		if err != nil {
			return err
		}
	}

	err := a.directory.meet(ctx, msg)
	if err != nil {
		return err
	}

	if a.IsCommand(msg) {
		return a.router.Handle(ctx, msg, chat) //nolint:wrapcheck // app is the Router with more.
	}

	var failures []error

	for _, l := range a.listeners {
		if l.takes(msg) {
			failures = append(failures, l.handle(ctx, msg, chat))
		}
	}

	return errors.Join(failures...)
}

// Observe implements messaging.Observer.
func (a *app) Observe(ctx context.Context, heard messaging.Overheard) error {
	if len(a.overhear) == 0 || a.IsCommand(heard.Message) {
		return nil
	}

	if heard.Group {
		err := a.places.settle(ctx, heard.Chat, heard.Community)
		if err != nil {
			return err
		}
	}

	failures := make([]error, 0, len(a.overhear))
	for _, read := range a.overhear {
		failures = append(failures, read(ctx, heard))
	}

	return errors.Join(failures...)
}

// Screens implements messaging.Screener.
func (a *app) Screens() bool { return len(a.screens) > 0 }

// Screen implements messaging.Screener. The first module that stops a message
// ends the screening.
func (a *app) Screen(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (bool, error) {
	if msg.Group {
		err := a.places.settle(ctx, msg.Chat, msg.Community)
		if err != nil {
			return true, err
		}
	}

	failures := make([]error, 0, len(a.screens))
	for _, look := range a.screens {
		keep, err := look(ctx, msg, chat)
		if err == nil && !keep {
			return false, nil
		}

		failures = append(failures, err)
	}

	return true, errors.Join(failures...)
}

// HandleJoin implements messaging.JoinHandler.
func (a *app) HandleJoin(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error {
	err := a.places.settle(ctx, join.Lobby, join.Community)
	if err != nil {
		return err
	}

	failures := make([]error, 0, len(a.onJoin))
	for _, handle := range a.onJoin {
		failures = append(failures, handle(ctx, join, chat))
	}

	return errors.Join(failures...)
}

// IsCommand implements messaging.Commander.
func (a *app) IsCommand(msg messaging.Message) bool { return a.router != nil && a.router.Wants(msg) }
