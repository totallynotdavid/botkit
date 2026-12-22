package messaging

import "context"

// CommandLister is an optional App interface for a bot whose commands a service
// can show in a menu. The app still receives a picked command as a Message that
// holds what the user would have typed.
type CommandLister interface {
	ListCommands() []CommandSpec
}

// CommandMenu is an optional Transport interface for a service that shows
// commands in a menu. The runtime calls OfferCommands before Connect.
type CommandMenu interface {
	OfferCommands(specs []CommandSpec)
}

// Replier is an optional Transport interface for a service where some messages
// are answered in a place of their own, and not by writing in the chat.
type Replier interface {
	ReplyText(ctx context.Context, msg Message, text string) (Sent, error)
	ReplyImage(ctx context.Context, msg Message, img Image) error
}

// Asker is an optional Transport interface for a service where a bot does not
// see every message, so a question must say that it wants an answer.
type Asker interface {
	// AskText is ReplyText for a question that the sender of msg answers.
	AskText(ctx context.Context, msg Message, question string) (Sent, error)
}

// CommandSpec describes a command to a CommandMenu.
type CommandSpec struct {
	Name        string
	Description string
	// Typed starts the message that runs the command, such as "!warn". The
	// parameters the user filled in follow it in order, separated by spaces.
	Typed  string
	Scope  Scope
	Params []Param
	// Does are the actions the bot itself carries out in a community for this
	// command. A service that gives each bot its own permissions asks for these.
	Does []Action
}

// Scope says where a command works.
type Scope int

const (
	Anywhere Scope = iota
	OnlyDirect
	OnlyCommunity
)

// Param is one value a command takes.
type Param struct {
	Name        string
	Description string
	Kind        ParamKind
	Required    bool
	// Choices, when set, are the only values a Text parameter takes.
	Choices []string
}

// ParamKind is what a service lets the user pick for a parameter. The app reads
// a picked member, role or channel as a mention of it.
type ParamKind int

const (
	Text ParamKind = iota
	Member
	Role
	Channel
)

// ReplyText answers msg through to, in the chat when to is not a Replier.
func ReplyText(ctx context.Context, to Transport, msg Message, text string) (Sent, error) {
	service, err := ServiceFor(to, msg.Chat)
	if err != nil {
		return Sent{}, err
	}

	if replier, ok := service.(Replier); ok {
		return replier.ReplyText(ctx, msg, text) //nolint:wrapcheck // the caller names the operation.
	}

	return service.SendText(ctx, msg.Chat, text) //nolint:wrapcheck // the caller names the operation.
}

// AskText is ReplyText for a question that the sender of msg answers.
func AskText(ctx context.Context, to Transport, msg Message, question string) (Sent, error) {
	service, err := ServiceFor(to, msg.Chat)
	if err != nil {
		return Sent{}, err
	}

	if asker, ok := service.(Asker); ok {
		return asker.AskText(ctx, msg, question) //nolint:wrapcheck // the caller names the operation.
	}

	return ReplyText(ctx, service, msg, question)
}

// ReplyImage is ReplyText for an image.
func ReplyImage(ctx context.Context, to Transport, msg Message, img Image) error {
	service, err := ServiceFor(to, msg.Chat)
	if err != nil {
		return err
	}

	if replier, ok := service.(Replier); ok {
		return replier.ReplyImage(ctx, msg, img) //nolint:wrapcheck // the caller names the operation.
	}

	return service.SendImage(ctx, msg.Chat, img) //nolint:wrapcheck // the caller names the operation.
}
