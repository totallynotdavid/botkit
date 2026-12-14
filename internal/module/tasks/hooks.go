package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

func (t *tasks) hooks() []cli.Hook {
	return []cli.Hook{
		{Pattern: "POST /tasks", Handle: t.receive},
		{Pattern: "GET /tasks/{id}", Handle: t.status},
	}
}

// order is the body of POST /tasks.
type order struct {
	// Channel is the address that the webhook command shows.
	Channel messaging.Address `json:"channel"`
	// To is a member's ID on the service, or a phone number on WhatsApp.
	To   string `json:"to"`
	Text string `json:"text"`
}

// receipt is the answer to both requests.
type receipt struct {
	ID   int64 `json:"id"`
	Done bool  `json:"done"`
}

type missing struct {
	Error string `json:"error"`
}

// receive gives a task for another program. A task nobody was told about is not
// kept, so the program can send it again.
func (t *tasks) receive(request *http.Request, transport messaging.Transport) (cli.Response, error) {
	ctx := request.Context()

	asked, err := readOrder(request)
	if err != nil {
		return cli.Response{}, err
	}

	given, mention, err := t.address(ctx, transport, asked)
	if err != nil {
		return cli.Response{}, err
	}

	number, err := t.store.add(ctx, given)
	if err != nil {
		return cli.Response{}, err
	}

	err = transport.SendText(ctx, given.channel, t.announcement(number, mention, given.text))
	if err != nil {
		// The request may have run out of time.
		removeErr := t.store.remove(context.WithoutCancel(ctx), number)

		return cli.Response{}, errors.Join(fmt.Errorf("announce task in %s: %w", given.channel, err), removeErr)
	}

	return cli.Response{Status: http.StatusCreated, Body: receipt{ID: number}}, nil
}

func readOrder(request *http.Request) (order, error) {
	var asked order

	body := json.NewDecoder(request.Body)
	body.DisallowUnknownFields()

	err := body.Decode(&asked)
	if err != nil {
		return order{}, messaging.Refuse("Send JSON such as {\"channel\": \"...\", \"to\": \"...\", \"text\": \"...\"}.")
	}

	asked.To, asked.Text = strings.TrimSpace(asked.To), strings.TrimSpace(asked.Text)
	if asked.Channel == "" || asked.To == "" || asked.Text == "" {
		return order{}, messaging.Refuse("A task needs a channel, a to and a text.")
	}

	err = module.CheckLength(asked.Text)
	if err != nil {
		return order{}, fmt.Errorf("check the text: %w", err)
	}

	return asked, nil
}

// address finds the channel and the member of asked.
func (t *tasks) address(ctx context.Context, transport messaging.Transport, asked order) (given *task, mention string, err error) {
	community, err := t.store.accepting(ctx, asked.Channel)
	if err != nil {
		return nil, "", err
	}

	if community == "" {
		return nil, "", messaging.Refuse("That channel takes no tasks. A manager has to write %swebhook in it.", t.prefix)
	}

	server, err := messaging.CommunityAt(transport, community)
	if err != nil {
		return nil, "", fmt.Errorf("reach the community: %w", err)
	}

	member, err := server.FindMember(ctx, community, asked.To)
	if err != nil {
		return nil, "", fmt.Errorf("find member: %w", err)
	}

	return &task{
		community: community, channel: asked.Channel, assignee: member.Address, name: member.Name, text: asked.Text,
	}, member.Mention, nil
}

// status tells whether a task is done. It knows only the tasks programs sent:
// what members ask of each other is theirs.
func (t *tasks) status(request *http.Request, _ messaging.Transport) (cli.Response, error) {
	none := cli.Response{Status: http.StatusNotFound, Body: missing{Error: "There is no such task."}}

	number, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
	if err != nil {
		return none, nil //nolint:nilerr // an ID that is no number names no task.
	}

	found, err := t.store.find(request.Context(), number)
	if err != nil {
		return cli.Response{}, err
	}

	if len(found) == 0 || found[0].author != "" {
		return none, nil
	}

	return cli.Response{Status: http.StatusOK, Body: receipt{ID: number, Done: !found[0].finished.IsZero()}}, nil
}
