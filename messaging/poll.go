package messaging

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const minOptions = 2

// Poll is a question that the people of a chat vote on. The service counts the
// votes and shows them. On Discord a poll ends after a week.
type Poll struct {
	Question string
	Options  []string
	// Several lets a person choose more than one option.
	Several bool
}

// Check refuses a poll that a service with these limits would not take.
func (p Poll) Check(limits Limits) error {
	if p.Question == "" {
		return Refuse("A poll needs a question.")
	}

	if utf8.RuneCountInString(p.Question) > limits.PollQuestion {
		return Refuse("That question is too long. A poll takes one of up to %d characters.", limits.PollQuestion)
	}

	if len(p.Options) < minOptions || len(p.Options) > limits.PollOptions {
		return Refuse("A poll takes %d to %d options.", minOptions, limits.PollOptions)
	}

	for index, option := range p.Options {
		if option == "" {
			return Refuse("Option %d of the poll is empty.", index+1)
		}

		if utf8.RuneCountInString(option) > limits.PollOption {
			return Refuse("Option %d is too long. An option has up to %d characters.", index+1, limits.PollOption)
		}

		if slices.Contains(p.Options[:index], option) {
			return Refuse("Two options of the poll are the same: %s.", option)
		}
	}

	return nil
}

// String is the poll for a service without polls.
func (p Poll) String() string {
	var text strings.Builder

	text.WriteString(p.Question)

	for index, option := range p.Options {
		fmt.Fprintf(&text, "\n%d. %s", index+1, option)
	}

	return text.String()
}

// Polls is an optional Transport interface for a service with polls of its own.
type Polls interface {
	SendPoll(ctx context.Context, recipient Address, poll Poll) error
}

// PollReplier is an optional Transport interface for replying to an interaction
// or message with a poll.
type PollReplier interface {
	ReplyPoll(ctx context.Context, msg Message, poll Poll) error
}

// ReplyPoll answers msg with poll, or with its text when the service has no
// polls. It returns the *RefusalError of Poll.Check for one that does not pass.
func ReplyPoll(ctx context.Context, client Transport, msg Message, poll Poll) error {
	limits, err := LimitsOf(client, msg.Chat)
	if err != nil {
		return err
	}

	err = poll.Check(limits)
	if err != nil {
		return err
	}

	service, err := ServiceFor(client, msg.Chat)
	if err != nil {
		return err
	}

	if replier, ok := service.(PollReplier); ok {
		return replier.ReplyPoll(ctx, msg, poll) //nolint:wrapcheck // the caller names the operation.
	}

	if sender, ok := service.(Polls); ok {
		return sender.SendPoll(ctx, msg.Chat, poll) //nolint:wrapcheck // the caller names the operation.
	}

	_, err = ReplyText(ctx, service, msg, poll.String())

	return err
}
