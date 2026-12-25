package tickets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	roleParam    = "role"
	channelParam = "channel"
	textParam    = "text"
)

func (d *desk) commands() []module.Command {
	arranges := []messaging.Action{messaging.ArrangeChats}

	return []module.Command{
		{
			Name:        "desk",
			Description: "Post the button that opens a ticket",
			Usage:       "desk [role]",
			Examples:    []string{"desk", "desk @staff"},
			Params:      []messaging.Param{{Name: roleParam, Description: "Who else answers tickets", Kind: messaging.Role}},
			Does:        arranges,
			Run:         d.post,
		},
		{
			Name:        "desklog",
			Description: "Choose where the transcripts of closed tickets go",
			Usage:       "desklog <channel>",
			Params: []messaging.Param{
				{Name: channelParam, Description: "A channel the staff read", Kind: messaging.Channel, Required: true},
			},
			Run: d.keepLog,
		},
		{
			Name:        openCommand,
			Description: "Open a private channel with the staff",
			Usage:       openCommand + " [subject]",
			Params:      []messaging.Param{{Name: textParam, Description: "What it is about"}},
			Does:        arranges,
			Run:         d.open,
		},
		{
			Name:        claimCommand,
			Description: "Take the ticket you write in",
			Usage:       claimCommand,
			Run:         d.claim,
		},
		{
			Name:        closeCommand,
			Description: "Close the ticket you write in",
			Usage:       closeCommand + " [reason]",
			Params:      []messaging.Param{{Name: textParam, Description: "Why"}},
			Does:        arranges,
			Run:         d.close,
		},
	}
}

// post saves who answers tickets and posts the button where it was asked for.
func (d *desk) post(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ArrangeChats, "")
	if err != nil {
		return err
	}

	if ref := req.Arg(roleParam); ref != "" {
		role, err := req.Role(ctx, ref)
		if err != nil {
			return err
		}

		err = d.store.setRole(ctx, req.Message.Community, role.Address)
		if err != nil {
			return err
		}
	}

	err = req.Chat.SendButtons(ctx, "Need help from the staff?",
		messaging.Button{Label: "Open a ticket", Command: req.Prefix + openCommand})
	if err != nil {
		return fmt.Errorf("post the desk: %w", err)
	}

	return nil
}

func (d *desk) keepLog(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ArrangeChats, "")
	if err != nil {
		return err
	}

	channel, err := req.Channel(ctx, req.Arg(channelParam))
	if err != nil {
		return err
	}

	err = d.store.setLog(ctx, req.Message.Community, channel.Address)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "Transcripts go to %s.", channel.Mention)
}

// open makes the private chat of a ticket. A member has one open at a time.
func (d *desk) open(ctx context.Context, req module.Request) error {
	if req.Server == nil {
		return messaging.Refuse("Open a ticket in the community, not here.")
	}

	maker, err := req.ChatMaker()
	if err != nil {
		return err
	}

	community, opener := req.Message.Community, req.Message.User

	err = d.dropGone(ctx, req)
	if err != nil {
		return err
	}

	number, err := d.store.reserve(ctx, community, opener)
	if err != nil {
		return err
	}

	settings, err := d.store.settings(ctx, community)
	if err != nil {
		return err
	}

	spec := messaging.ChatSpec{
		Name: "ticket-" + strconv.FormatInt(number, 10), Private: true, Members: []messaging.Address{opener},
	}
	if settings.role != "" {
		spec.Roles = []messaging.Address{settings.role}
	}

	place, err := maker.CreateChat(ctx, community, opener, spec)
	if err != nil {
		return errors.Join(fmt.Errorf("make the ticket: %w", err), d.store.drop(ctx, number))
	}

	err = d.store.place(ctx, number, place.Address)
	if err != nil {
		return err
	}

	err = d.greet(ctx, req, place.Address)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "Your ticket is %s.", place.Mention)
}

// dropGone forgets the ticket of the author whose channel somebody deleted by
// hand, and refuses when it is still there.
func (d *desk) dropGone(ctx context.Context, req module.Request) error {
	open, found, err := d.store.ticketOf(ctx, req.Message.Community, req.Message.User)
	if err != nil || !found {
		return err
	}

	channel, err := req.Channel(ctx, string(open.chat))

	if _, ok := errors.AsType[*messaging.RefusalError](err); ok {
		return d.store.drop(ctx, open.id)
	}

	if err != nil {
		return fmt.Errorf("find the open ticket: %w", err)
	}

	return messaging.Refuse("You have a ticket open: %s.", channel.Mention)
}

func (d *desk) greet(ctx context.Context, req module.Request, chat messaging.Address) error {
	text := req.Message.PushName + " opened this ticket."
	if subject := req.Arg(textParam); subject != "" {
		text = req.Message.PushName + " opened this ticket: " + subject
	}

	err := req.Chat.In(chat).SendButtons(ctx, text,
		messaging.Button{Label: "Claim", Command: req.Prefix + claimCommand},
		messaging.Button{Label: "Close", Command: req.Prefix + closeCommand},
	)
	if err != nil {
		return fmt.Errorf("greet in the ticket: %w", err)
	}

	return nil
}

// here is the ticket of the chat that req was written in. Only the people who
// see that chat can write there, so it is all the permission a ticket takes.
func (d *desk) here(ctx context.Context, req module.Request) (ticket, error) {
	open, found, err := d.store.ticketIn(ctx, req.Message.Chat)
	if err != nil {
		return ticket{}, err
	}

	if !found {
		return ticket{}, messaging.Refuse("Write that in a ticket.")
	}

	return open, nil
}

func (d *desk) claim(ctx context.Context, req module.Request) error {
	open, err := d.here(ctx, req)
	if err != nil {
		return err
	}

	if open.opener == req.Message.User {
		return messaging.Refuse("This is your own ticket. Somebody of the staff takes it.")
	}

	claimed, err := d.store.claim(ctx, open.id, req.Message.PushName)
	if err != nil {
		return err
	}

	if !claimed {
		return messaging.Refuse("%s has this one.", open.claimer)
	}

	// Sent to the chat, so that everyone there sees who answers, also after a press.
	err = req.Chat.In(req.Message.Chat).Send(ctx, req.Message.PushName+" takes this ticket.")
	if err != nil {
		return fmt.Errorf("announce the claim: %w", err)
	}

	return nil
}

// close sends the transcript to the log and deletes the chat.
func (d *desk) close(ctx context.Context, req module.Request) error {
	open, err := d.here(ctx, req)
	if err != nil {
		return err
	}

	maker, err := req.ChatMaker()
	if err != nil {
		return err
	}

	err = d.archive(ctx, req, open)
	if err != nil {
		return err
	}

	err = maker.DeleteChat(ctx, req.Message.Community, open.chat)
	if err != nil {
		return fmt.Errorf("delete the ticket: %w", err)
	}

	d.log.InfoContext(ctx, "ticket_closed", slog.Int64("ticket", open.id), slog.Any("by", req.Message.User))

	err = req.Forget(ctx, open.chat)
	if err != nil {
		return fmt.Errorf("forget the ticket: %w", err)
	}

	return nil
}

// archive posts the transcript of open to the log, if the community has one.
func (d *desk) archive(ctx context.Context, req module.Request, open ticket) error {
	settings, err := d.store.settings(ctx, req.Message.Community)
	if err != nil || settings.log == "" {
		return err
	}

	lines, err := d.store.lines(ctx, open.id)
	if err != nil {
		return err
	}

	var text strings.Builder

	for _, said := range lines {
		fmt.Fprintf(&text, "%s %s: %s\n", said.at.UTC().Format(time.DateTime), said.name, said.text)
	}

	summary := fmt.Sprintf("Ticket %d, closed by %s.", open.id, req.Message.PushName)
	if reason := req.Arg(textParam); reason != "" {
		summary += " " + reason
	}

	log := req.Chat.In(settings.log)

	if text.Len() == 0 {
		err = log.Send(ctx, summary+" Nothing was said in it.")
	} else {
		err = log.SendFile(ctx, messaging.File{
			Name: fmt.Sprintf("ticket-%d.txt", open.id), Data: []byte(text.String()), Caption: summary,
		})
	}

	if err != nil {
		return fmt.Errorf("send the transcript: %w", err)
	}

	return nil
}
