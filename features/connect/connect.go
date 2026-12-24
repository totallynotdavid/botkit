// Package connect is the module that lets the admins of two communities connect
// them, such as a Discord server and a WhatsApp community, and announce once in
// all of them. Each side proves that its admins agree: one asks for a code, the
// other writes it, and the first confirms. A connection lets each side announce
// in the other, and invite its members to events, and nothing more.
//
// A community can also connect a public feed, such as a WhatsApp channel, which
// then gets its announcements. Events stay out of feeds: nobody can answer there.
package connect

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	moduleName = "connect"

	// codeLength makes codes of 40 random bits, too many to guess one in its
	// lifetime at the rate the bot answers.
	codeLength   = 8
	codeLifetime = 10 * time.Minute

	confirmation = "confirm"
)

type connect struct {
	store   *store
	network *Network
	log     *slog.Logger
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &connect{store: store, network: &Network{store: store, log: host.Log}, log: host.Log}

	return module.Module{Name: moduleName, About: "Connects communities, to announce in all of them.", Commands: feature.commands(), OnMove: follow, OnDelete: end}, nil
}

func (c *connect) commands() []module.Command {
	return []module.Command{
		{
			Name:        moduleName,
			Description: "Connect this community to another one or to a channel, to announce there too",
			Usage:       "connect [<code> | confirm | <channel link>]",
			Examples: []string{
				moduleName, "connect 7KQ2M4XD", "connect confirm", "connect https://whatsapp.com/channel/0029Va...",
			},
			Params: []messaging.Param{
				{Name: "code", Description: "The code from the other community, confirm, or the link of a channel"},
			},
			Run: authorized(c.connect),
		},
		{
			Name:        "connections",
			Description: "List the communities and channels connected to this one",
			Usage:       "connections",
			Run:         authorized(c.list),
		},
		{
			Name:        "disconnect",
			Description: "End the connection to another community or a channel",
			Usage:       "disconnect <number>",
			Examples:    []string{"disconnect 1"},
			Params:      []messaging.Param{{Name: "number", Description: "Its number in the list of connections"}},
			Run:         authorized(c.disconnect),
		},
		{
			Name:        "announce",
			Description: "Post news here and everywhere this community is connected to",
			Usage:       "announce <text>",
			Examples:    []string{"announce The tournament starts on Friday at 19:00"},
			Params:      []messaging.Param{{Name: "text", Description: "The news"}},
			Run:         authorized(c.announce),
		},
	}
}

// authorized runs a command only for those who manage the community.
func authorized(run func(context.Context, module.Request) error) func(context.Context, module.Request) error {
	return func(ctx context.Context, req module.Request) error {
		err := req.Authorize(ctx, messaging.ManageCommunity, "")
		if err != nil {
			return err
		}

		return run(ctx, req)
	}
}

func (c *connect) connect(ctx context.Context, req module.Request) error {
	switch {
	case req.Args == "":
		return c.offer(ctx, req)
	case strings.EqualFold(req.Args, confirmation):
		return c.confirm(ctx, req)
	case module.IsLink(req.Args):
		return c.connectFeed(ctx, req)
	default:
		return c.claim(ctx, req)
	}
}

func (c *connect) offer(ctx context.Context, req module.Request) error {
	own, err := side(ctx, req)
	if err != nil {
		return err
	}

	code := rand.Text()[:codeLength]

	err = c.store.issue(ctx, own, code, req.Message.Time.Add(codeLifetime))
	if err != nil {
		return err
	}

	return req.Reply(ctx, "An admin of the other community writes `%sconnect %s` there in the next %d minutes. "+
		"Then I ask you here to confirm.", req.Prefix, code, int(codeLifetime.Minutes()))
}

// claim asks the community that wants the connection whether the one that wrote
// its code is the right one. Everyone in a chat can read a code posted there,
// so whoever writes it first may be a stranger.
func (c *connect) claim(ctx context.Context, req module.Request) error {
	own, err := side(ctx, req)
	if err != nil {
		return err
	}

	owner, err := c.store.claim(ctx, own, strings.ToUpper(req.Args),
		req.Message.Time, req.Message.Time.Add(codeLifetime))
	if err != nil {
		return err
	}

	if owner == nil {
		return messaging.Refuse("That code is wrong, used or too old. An admin of the other community gets one with `%sconnect`.",
			req.Prefix)
	}

	if owner.community == own.community {
		return messaging.Refuse("That code is from this same community. Write it in the other one.")
	}

	err = req.Chat.SendTo(ctx, owner.chat, fmt.Sprintf(
		"%s wants to connect this community to %s. From then on, the admins of each can announce in the other. "+
			"If you expected that, an admin writes `%sconnect %s` here in the next %d minutes. If not, ignore this.",
		req.Message.Account, own.name, req.Prefix, confirmation, int(codeLifetime.Minutes())))
	if err != nil {
		return fmt.Errorf("ask %s to confirm: %w", owner.community, err)
	}

	return req.Reply(ctx, "I asked %s to confirm.", owner.name)
}

func (c *connect) confirm(ctx context.Context, req module.Request) error {
	community := req.Message.Community

	connected, err := c.store.confirm(ctx, community, req.Message.Time)
	if err != nil {
		return err
	}

	if connected == nil {
		return messaging.Refuse("There is nothing to confirm. Write `%sconnect` to get a code for the other community.", req.Prefix)
	}

	c.log.InfoContext(ctx, "communities_connected",
		"community", community, "other", connected.other.community, "by", req.Message.User)
	c.notify(ctx, req, connected.other, fmt.Sprintf(
		"This community is now connected to %s. Write `%sannounce <text>` to post news in both. "+
			"`%sconnections` shows how to undo it.", connected.own.name, req.Prefix, req.Prefix))

	return req.Reply(ctx, "This community is now connected to %s. Write `%sannounce <text>` to post news in both.",
		connected.other.name, req.Prefix)
}

func (c *connect) list(ctx context.Context, req module.Request) error {
	connected, feeds, err := c.all(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	names := make([]string, 0, len(connected)+len(feeds))
	for _, each := range connected {
		names = append(names, each.name)
	}

	for _, feed := range feeds {
		names = append(names, feed.Name)
	}

	if len(names) == 0 {
		return req.Reply(ctx, "This community is connected to nothing. Write `%sconnect` to start.", req.Prefix)
	}

	var list strings.Builder
	for index, name := range names {
		fmt.Fprintf(&list, "%d. %s\n", index+1, name)
	}

	return req.Reply(ctx, "Connected to:\n%sUse `%sdisconnect <number>` to end one.", list.String(), req.Prefix)
}

// all returns what own is connected to, in the order that numbers it: the
// communities, and then the feeds.
func (c *connect) all(ctx context.Context, own messaging.Address) ([]community, []messaging.Entity, error) {
	connected, err := c.store.connections(ctx, own)
	if err != nil {
		return nil, nil, err
	}

	feeds, err := c.store.feeds(ctx, own)
	if err != nil {
		return nil, nil, err
	}

	return connected, feeds, nil
}

func (c *connect) disconnect(ctx context.Context, req module.Request) error {
	if req.Args == "" {
		return req.Incomplete()
	}

	connected, feeds, err := c.all(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	number, err := strconv.Atoi(req.Args)
	if err != nil || number < 1 || number > len(connected)+len(feeds) {
		return messaging.Refuse("That is not a number from `%sconnections`.", req.Prefix)
	}

	if number > len(connected) {
		return c.disconnectFeed(ctx, req, feeds[number-len(connected)-1])
	}

	other := connected[number-1]

	ended, err := c.store.disconnect(ctx, req.Message.Community, other.community)
	if err != nil {
		return err
	}

	c.log.InfoContext(ctx, "communities_disconnected",
		"community", req.Message.Community, "other", other.community, "by", req.Message.User)
	c.notify(ctx, req, other, ended+" ended its connection to this community.")

	return req.Reply(ctx, "This community is no longer connected to %s.", other.name)
}

// notify tells another community what changed. The change stands even when the
// notice fails.
func (c *connect) notify(ctx context.Context, req module.Request, other community, text string) {
	err := req.Chat.SendTo(ctx, other.chat, text)
	if err != nil {
		c.log.WarnContext(ctx, "connect: notice not sent", "to", other.community, "error", err)
	}
}

func (c *connect) announce(ctx context.Context, req module.Request) error {
	if req.Args == "" {
		return req.Incomplete()
	}

	err := module.CheckLength(req.Args)
	if err != nil {
		return err
	}

	missed, err := c.network.Announce(ctx, req, req.Args)
	if err != nil {
		return err
	}

	alsoMissed, err := c.announceInFeeds(ctx, req, req.Args)
	if err != nil {
		return err
	}

	missed = append(missed, alsoMissed...)

	if len(missed) > 0 {
		return messaging.Refuse("I posted it here, but not everywhere:\n%s", strings.Join(missed, "\n"))
	}

	return nil
}

// side is the community of the request, under the name its members see.
func side(ctx context.Context, req module.Request) (community, error) {
	name, err := req.Server.CommunityName(ctx, req.Message.Community)
	if err != nil {
		return community{}, fmt.Errorf("read the community's name: %w", err)
	}

	return community{community: req.Message.Community, chat: req.Message.Chat, name: module.Preview(name)}, nil
}
