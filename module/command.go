package module

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/command"
	"github.com/risinghq/botkit/messaging"
)

const (
	// maxText bounds what a community stores, so a message with it fits in one
	// Discord message of 2000 characters.
	maxText = 1500

	previewLength = 60
)

// Place says where a command works.
type Place int

const (
	// InCommunity is the place of a command that says nothing.
	InCommunity Place = iota
	// InDirect is a direct chat with the bot, for what the others in a community
	// should not read. Its requests have no Server.
	InDirect
	// InBoth is either. Only the requests from a community have a Server.
	InBoth
)

func (p Place) scope() messaging.Scope {
	switch p {
	case InDirect:
		return messaging.OnlyDirect
	case InBoth:
		return messaging.Anywhere
	case InCommunity:
		return messaging.OnlyCommunity
	}

	return messaging.OnlyCommunity
}

const (
	// here is how a user names the chat they write in.
	here     = "here"
	thisChat = "this chat"

	// announcements is how a user names the chat for news.
	announcements = "announcements"
)

// Command is a command that works inside a community, or in a direct chat.
type Command struct {
	Name        string
	Description string
	Place       Place
	// Usage and Examples start with the name and leave out the prefix.
	Usage    string
	Examples []string
	// Params are the values the command takes, in order. Request.Arg reads them,
	// and a service with a command menu asks for each. A request with fewer values
	// than are Required is refused before Run. Without Params, the menu of a
	// command whose Usage has arguments asks for one text.
	Params []messaging.Param
	// Does are the actions the bot itself carries out in the community, such as
	// KickMember. The bot asks a Discord server for the permissions they take.
	// Leave out what only the member needs a permission for, such as
	// ManageCommunity.
	Does []messaging.Action
	// Run handles one use. A returned *messaging.RefusalError is sent to the
	// user. Any other error is logged, and the bot reacts with ❌.
	Run func(ctx context.Context, req Request) error
}

// routed is a Command as the router runs it.
type routed struct {
	Command

	isOn    gate
	prefix  string
	isOwner func(ctx context.Context, user messaging.Address) (bool, error)
	forget  func(ctx context.Context, place messaging.Address) error
}

func (c *routed) Name() string { return c.Command.Name }

func (c *routed) Info() command.Info {
	info := command.Info{
		Description: c.Description, Usage: c.prefix + c.Usage, Scope: c.Place.scope(), Params: c.Params,
		Does: c.Does, Hidden: !c.isOn(),
	}

	for _, example := range c.Examples {
		info.Examples = append(info.Examples, c.prefix+example)
	}

	return info
}

func (c *routed) Run(ctx context.Context, msg messaging.Message, args string, chat *messaging.Chat) error {
	// The command still answers, because the menu of a service shows it until the
	// bot starts again.
	if !c.isOn() {
		return messaging.Refuse("%#q is switched off.", c.prefix+c.Command.Name)
	}

	req := Request{
		Message: msg, Args: args, Chat: chat, Prefix: c.prefix,
		command: c.Command.Name, params: c.Params, isOwner: c.isOwner, forget: c.forget,
	}

	req, err := req.in(c.Place)
	if err != nil {
		return err
	}

	return c.start(ctx, req)
}

// start runs the command unless the request has fewer values than the command
// requires. Discord checks that by itself, and a typed command does not.
func (c *routed) start(ctx context.Context, req Request) error {
	required := 0

	for _, param := range c.Params {
		if param.Required {
			required++
		}
	}

	if len(strings.Fields(req.Args)) < required {
		return req.Incomplete()
	}

	return c.Command.Run(ctx, req)
}

// Request is one use of a command.
type Request struct {
	Message messaging.Message
	// Args is the text after the command's name.
	Args string
	Chat *messaging.Chat
	// Server is the community the request came from, or nil in a direct chat.
	Server messaging.Community
	// Prefix starts a command, for a reply that names one.
	Prefix string

	command string
	params  []messaging.Param
	isOwner func(ctx context.Context, user messaging.Address) (bool, error)
	forget  func(ctx context.Context, place messaging.Address) error
}

// Arg is the value of the parameter called name in the Params of the command, or
// "" when the user left it out. Each value is one word, and the last parameter
// takes the rest of Args. An optional parameter that has others after it cannot
// be told from them, so such a command reads Args itself. A name that is not in
// Params is a programming error, and Arg panics.
func (r Request) Arg(name string) string {
	rest := strings.TrimSpace(r.Args)

	for i, param := range r.params {
		value := rest
		if i < len(r.params)-1 {
			value, rest = CutWord(rest)
		}

		if param.Name == name {
			return value
		}
	}

	panic(fmt.Sprintf("module: command %q has no parameter %q", r.command, name))
}

// Forget drops what the modules keep about a place that no longer exists.
func (r Request) Forget(ctx context.Context, place messaging.Address) error {
	return r.forget(ctx, place)
}

// Authorize refuses the request unless its author may do action to target.
func (r Request) Authorize(ctx context.Context, action messaging.Action, target messaging.Address) error {
	err := r.Server.Authorize(ctx, r.Message.Community, r.Message.User, action, target)
	if err != nil {
		return fmt.Errorf("authorize: %w", err)
	}

	return nil
}

// Member finds the member the user named.
func (r Request) Member(ctx context.Context, ref string) (messaging.Entity, error) {
	member, err := r.Server.FindMember(ctx, r.Message.Community, ref)
	if err != nil {
		return messaging.Entity{}, fmt.Errorf("find member: %w", err)
	}

	return member, nil
}

// Roles returns the community's roles, or refuses where the service has none.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) Roles() (messaging.Roles, error) {
	return capability[messaging.Roles](r, "There are no roles here.")
}

// TimeOuts returns the community's timeouts, or refuses where the service has
// none.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) TimeOuts() (messaging.TimeOuts, error) {
	return capability[messaging.TimeOuts](r, "I can't time out members here.")
}

// Calls returns the community's calls, or refuses where the bot cannot join one.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) Calls() (messaging.Calls, error) {
	return capability[messaging.Calls](r, "I can't join calls here.")
}

// Players returns the community's calls to play in, or refuses where the bot
// cannot play.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) Players() (messaging.Players, error) {
	return capability[messaging.Players](r, "I can't play in calls here.")
}

// ChatMaker returns the community as one that takes new chats, or refuses where
// the bot cannot make one.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) ChatMaker() (messaging.ChatMaker, error) {
	return capability[messaging.ChatMaker](r, "I can't make a chat here.")
}

// ChatLinker returns the community as one that takes in chats which already
// exist, or refuses where a chat cannot move.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) ChatLinker() (messaging.ChatLinker, error) {
	return capability[messaging.ChatLinker](r, "Chats can't move in or out here.")
}

// Invites returns the community as one that people enter with a link, or
// refuses where the bot cannot get one.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) Invites() (messaging.Invites, error) {
	return capability[messaging.Invites](r, "I can't get a link here.")
}

// Channels returns the community as one with several chats, or refuses where
// the bot cannot look them up.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) Channels() (messaging.Channels, error) {
	return capability[messaging.Channels](r,
		"There are no channels here. Write `here` for this chat, or `announcements`.")
}

// Founder returns the service of the request if the bot's own account can start
// communities there. It also works in a direct chat.
//
//nolint:ireturn // the capability is an interface each transport implements.
func (r Request) Founder() (messaging.Founder, bool) {
	service, err := r.Chat.Service()
	if err != nil {
		return nil, false
	}

	founder, founds := service.(messaging.Founder)

	return founder, founds
}

// Role finds the role the user named.
func (r Request) Role(ctx context.Context, ref string) (messaging.Entity, error) {
	roles, err := r.Roles()
	if err != nil {
		return messaging.Entity{}, err
	}

	role, err := roles.FindRole(ctx, r.Message.Community, ref)
	if err != nil {
		return messaging.Entity{}, fmt.Errorf("find role: %w", err)
	}

	return role, nil
}

// Channel finds the channel the user named. Two words work on every service:
// "here" is the chat of the request, and "announcements" is where the community
// tells its members news.
func (r Request) Channel(ctx context.Context, ref string) (messaging.Entity, error) {
	if strings.EqualFold(ref, here) {
		return messaging.Entity{Address: r.Message.Chat, Name: thisChat, Mention: thisChat}, nil
	}

	if strings.EqualFold(ref, announcements) {
		chat, err := r.Server.FindAnnouncements(ctx, r.Message.Community)
		if err != nil {
			return messaging.Entity{}, fmt.Errorf("find announcements: %w", err)
		}

		return chat, nil
	}

	channels, err := r.Channels()
	if err != nil {
		return messaging.Entity{}, err
	}

	channel, err := channels.FindChannel(ctx, r.Message.Community, ref)
	if err != nil {
		return messaging.Entity{}, fmt.Errorf("find channel: %w", err)
	}

	return channel, nil
}

// IsLink reports whether what a user typed is a link, as Broadcast takes.
func IsLink(ref string) bool { return strings.Contains(ref, "://") }

// Feed finds where to publish what the user wrote: a channel, as Channel does,
// or the public feed a link names. A setting that writes about members takes a
// Channel, so that it never ends up in public.
func (r Request) Feed(ctx context.Context, ref string) (messaging.Entity, error) {
	if IsLink(ref) {
		return r.Broadcast(ctx, ref)
	}

	return r.Channel(ctx, ref)
}

// Broadcast finds the public feed that link names, on any service the bot runs
// on. A feed of the bot's own account is for the people who run the bot.
func (r Request) Broadcast(ctx context.Context, link string) (messaging.Entity, error) {
	feed, err := r.Chat.FindBroadcast(ctx, link)
	if errors.Is(err, messaging.ErrNoBroadcasts) {
		return messaging.Entity{}, messaging.Refuse("I cannot post to a link. None of the services I run on has public channels.")
	}

	if err != nil {
		return messaging.Entity{}, fmt.Errorf("find the feed: %w", err)
	}

	if !feed.Own {
		return feed.Entity, nil
	}

	runsBot, err := r.isOwner(ctx, r.Message.User)
	if err != nil {
		return messaging.Entity{}, fmt.Errorf("check the owner: %w", err)
	}

	if !runsBot {
		return messaging.Entity{}, messaging.Deny("Only the people who run this bot can use that channel: it belongs to the bot's own account.")
	}

	return feed.Entity, nil
}

// Reply writes in the chat the request came from.
func (r Request) Reply(ctx context.Context, format string, args ...any) error {
	err := r.Chat.Send(ctx, fmt.Sprintf(format, args...))
	if err != nil {
		return fmt.Errorf("reply: %w", err)
	}

	return nil
}

// Incomplete refuses a request that lacks an argument.
func (r Request) Incomplete() error {
	return messaging.Refuse("Something is missing there. See `%shelp %s`.", r.Prefix, r.command)
}

// in is the request with its Server, or a refusal where place does not allow it.
func (r Request) in(place Place) (Request, error) {
	if place == InDirect && r.Message.Group {
		return r, messaging.Refuse("Write me that in a direct message, not here.")
	}

	if place != InCommunity && !r.Message.Group {
		return r, nil
	}

	if r.Message.Community == "" && r.Message.Group {
		return r, messaging.Refuse("I can't tell which community this group is in right now. Try again in a minute.")
	}

	if r.Message.Community == "" {
		return r, messaging.Refuse("That only works inside a server or a group.")
	}

	server, err := r.Chat.Community()
	if err != nil {
		return r, fmt.Errorf("reach the community: %w", err)
	}

	r.Server = server

	return r, nil
}

// capability returns the community as a T, or refuses with the given text where
// the service cannot do what T does.
//
//nolint:ireturn // T is one of the capability interfaces in package bot.
func capability[T any](r Request, refusal string) (T, error) {
	able, ok := r.Server.(T)
	if !ok {
		return able, messaging.Refuse("%s", refusal)
	}

	return able, nil
}

// CutWord splits text at its first run of white space.
func CutWord(text string) (word, rest string) {
	text = strings.TrimSpace(text)

	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		return text, ""
	}

	return text[:end], strings.TrimSpace(text[end:])
}

// Preview is the start of text, on one line, for a list.
func Preview(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= previewLength {
		return string(runes)
	}

	return string(runes[:previewLength]) + "…"
}

// CheckLength refuses a text that is too long to store and send again.
func CheckLength(text string) error {
	if utf8.RuneCountInString(text) > maxText {
		return messaging.Refuse("That text is too long. Keep it under %d characters.", maxText)
	}

	return nil
}
