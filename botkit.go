// Package botkit builds chat bots that are written once and run on several
// messaging services. A bot is a list of modules, and a module is one feature:
// its commands, what it does when a member joins, its jobs and the HTTP requests
// it answers.
//
//	func main() {
//		botkit.Main(botkit.Bot{
//			Name:      "greeter",
//			Platforms: []botkit.Platform{discord.Platform(), whatsapp.Platform()},
//			Modules:   []botkit.New{hello, features.Identity},
//		})
//	}
//
//	func hello(context.Context, botkit.Host) (botkit.Module, error) {
//		return botkit.Module{Commands: []botkit.Command{{
//			Name:        "hello",
//			Description: "Say hello.",
//			Usage:       "hello",
//			Place:       botkit.InBoth,
//			Run: func(ctx context.Context, req botkit.Request) error {
//				return req.Reply(ctx, "Hello!")
//			},
//		}}}, nil
//	}
//
// The packages discord and whatsapp beside this one are the services, and
// features has modules ready to use.
//
// The names here are aliases of the runtime's own types. The runtime itself is
// internal, so it can change without breaking a bot.
package botkit

import (
	"context"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/internal/module/identity"
)

// A bot and its parts.
type (
	// Bot describes a bot: its Name, its Platforms and its Modules.
	Bot = module.Bot
	// Platform is a messaging service a bot can run on.
	Platform = cli.Platform
	// New sets a module up when the bot starts.
	New = module.New
	// Host is what New receives: the database, the log and the command prefix.
	Host = module.Host
	// Module is one feature of a bot: Commands, OnJoin, OnMove, Jobs and Hooks,
	// all optional.
	Module = module.Module
	// Move is a chat that now belongs to another community. A Module with tables
	// of its own takes its data along in OnMove.
	Move = module.Move
	// Command is a command people write in a chat or pick from Discord's menu.
	Command = module.Command
	// Request is one use of a command. Its methods reply, find the member, role
	// or channel the user named, and check the user's permission.
	Request = module.Request
	// Job is work a bot does on its own, every so often.
	Job = cli.Job
	// Hook is an HTTP request another program makes to the bot.
	Hook = cli.Hook
	// Response is the answer to a Hook.
	Response = cli.Response
	// Settings keeps what each community configures from the chat.
	Settings = module.Settings
	// People tells which accounts are one person's, on every service. A person
	// links them with the commands of features.Identity.
	People = identity.People
)

// What a bot reads from a service, and what it answers with.
type (
	// Address names a person, a chat or a community, with the service it is on.
	Address = bot.Address
	// Message is what somebody wrote.
	Message = bot.Message
	// MemberJoined is a person who joined a community.
	MemberJoined = bot.MemberJoined
	// Entity is a member, a role or a channel.
	Entity = bot.Entity
	// Chat answers the message or the join that the bot is handling.
	Chat = bot.Chat
	// Image is a picture to send.
	Image = bot.Image
	// Transport is the connection a Job or a Hook sends through.
	Transport = bot.Transport
	// Community looks up and removes members, and checks their permissions.
	Community = bot.Community
	// Roles is a Community whose members have roles, as on Discord.
	Roles = bot.Roles
	// TimeOuts is a Community that can keep a member from writing, as on
	// Discord.
	TimeOuts = bot.TimeOuts
	// Channels is a Community with several chats: the groups of a WhatsApp
	// community or the channels of a Discord server.
	Channels = bot.Channels
	// Invites is a Community that people enter with a link.
	Invites = bot.Invites
	// Invite is a link that lets a person in.
	Invite = bot.Invite
	// ChatLinker is a Community that takes in chats which already exist, as on
	// WhatsApp.
	ChatLinker = bot.ChatLinker
	// ChatMaker is a Community where the bot makes and deletes chats: a group in a
	// WhatsApp community or a channel in a Discord server.
	ChatMaker = bot.ChatMaker
	// ChatSpec describes the chat a ChatMaker makes.
	ChatSpec = bot.ChatSpec
	// Founder is a Transport that starts and ends communities and channels of its
	// own, as on WhatsApp.
	Founder = bot.Founder
	// NewPlace is what a ChatMaker or a Founder made.
	NewPlace = bot.NewPlace
	// RefusalError is an error whose text the user reads.
	RefusalError = bot.RefusalError
)

// Place says where a command works.
type Place = module.Place

// The places. A command that says nothing works only in a community.
const (
	InCommunity = module.InCommunity
	InDirect    = module.InDirect
	InBoth      = module.InBoth
)

// Param is one value a command takes, for a service that asks for each.
type Param = bot.Param

// ParamKind is what the user picks for a Param.
type ParamKind = bot.ParamKind

// The kinds of Param.
const (
	Text    = bot.Text
	Member  = bot.Member
	Role    = bot.Role
	Channel = bot.Channel
)

// Action is something the service guards with a permission. See
// Request.Authorize.
type Action = bot.Action

// The actions.
const (
	ManageCommunity = bot.ManageCommunity
	GrantRole       = bot.GrantRole
	WarnMember      = bot.WarnMember
	TimeOutMember   = bot.TimeOutMember
	KickMember      = bot.KickMember
	ArrangeChats    = bot.ArrangeChats
	InvitePeople    = bot.InvitePeople
	JoinCall        = bot.JoinCall
)

// Main runs the command line of b and exits. The exit status is 0 after SIGINT
// or SIGTERM, 78 when the bot's session ended and needs the operator, 1 for any
// other failure and 2 for bad usage.
func Main(b Bot) {
	cli.Main(b.Command())
}

// OpenSettings returns the settings of the module called name.
func OpenSettings(ctx context.Context, host Host, name string) (*Settings, error) {
	return module.OpenSettings(ctx, host, name)
}

// OpenPeople returns the linked accounts, for a module that treats them as one
// person.
func OpenPeople(ctx context.Context, host Host) (*People, error) {
	return identity.OpenPeople(ctx, host)
}

// CommunityAt returns the operations of community for a Job or a Hook, which
// have no Request.
//
//nolint:ireturn // the capability is an interface each service implements.
func CommunityAt(transport Transport, community Address) (Community, error) {
	return bot.CommunityAt(transport, community)
}

// Publish sends news to chat through transport. It also reaches the servers that
// follow a Discord announcement channel, unlike Transport.SendText.
func Publish(ctx context.Context, transport Transport, chat Address, text string) error {
	return bot.Publish(ctx, transport, chat, text)
}

// Refuse returns an error that tells the user why the bot cannot do what they
// asked.
func Refuse(format string, args ...any) error {
	return bot.Refuse(format, args...)
}

// Deny is Refuse for a user who lacks a permission.
func Deny(format string, args ...any) error {
	return bot.Deny(format, args...)
}

// CutWord splits the text of a command at its first run of white space.
func CutWord(text string) (word, rest string) {
	return module.CutWord(text)
}
